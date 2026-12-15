/*
Copyright 2022 The Kruise Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package rollout

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/tools/record"
	utilpointer "k8s.io/utils/pointer"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/openkruise/rollouts/api/v1beta1"
	"github.com/openkruise/rollouts/pkg/trafficrouting"
	"github.com/openkruise/rollouts/pkg/util"
)

func TestCalculateRolloutHash(t *testing.T) {
	cases := []struct {
		name       string
		getRollout func() *v1beta1.Rollout
		expectHash func() string
	}{
		{
			name: "hash, test1",
			getRollout: func() *v1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				return obj
			},
			expectHash: func() string {
				return "75746v7d5z9x59v5c7dff4wd9cv9cc28czf6c2z664w7zbb7vw2bzv76v99z6bd9"
			},
		},
		{
			name: "hash, test2",
			getRollout: func() *v1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.Strategy.Paused = true
				obj.Spec.Strategy.Canary.FailureThreshold = &intstr.IntOrString{Type: intstr.Int}
				obj.Spec.Strategy.Canary.Steps[0].Pause = v1beta1.RolloutPause{Duration: utilpointer.Int32(10)}
				return obj
			},
			expectHash: func() string {
				return "75746v7d5z9x59v5c7dff4wd9cv9cc28czf6c2z664w7zbb7vw2bzv76v99z6bd9"
			},
		},
		{
			name: "hash, test3",
			getRollout: func() *v1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.Strategy.Canary.Steps = []v1beta1.CanaryStep{
					{
						TrafficRoutingStrategy: v1beta1.TrafficRoutingStrategy{
							Traffic: utilpointer.String("50%"),
						},
					},
					{
						TrafficRoutingStrategy: v1beta1.TrafficRoutingStrategy{
							Traffic: utilpointer.String("100%"),
						},
					},
				}
				return obj
			},
			expectHash: func() string {
				return "db9c2x47d282c84z6684d598bzwf9b4x6ffb45fc456xdfv97945v2vb79w72c7z"
			},
		},
	}

	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			rollout := cs.getRollout()
			fc := fake.NewClientBuilder().WithScheme(scheme).WithObjects(rollout).Build()
			r := &RolloutReconciler{
				Client:                fc,
				Scheme:                scheme,
				Recorder:              record.NewFakeRecorder(10),
				finder:                util.NewControllerFinder(fc),
				trafficRoutingManager: trafficrouting.NewTrafficRoutingManager(fc),
			}
			r.canaryManager = &canaryReleaseManager{
				Client:                fc,
				trafficRoutingManager: r.trafficRoutingManager,
				recorder:              r.Recorder,
			}
			_ = r.calculateRolloutHash(rollout)
			if rollout.Annotations[util.RolloutHashAnnotation] != cs.expectHash() {
				t.Fatalf("expect(%s), but get(%s)", cs.expectHash(), rollout.Annotations[util.RolloutHashAnnotation])
			}
		})
	}
}

func TestCalculateRolloutStatus(t *testing.T) {
	cases := []struct {
		name        string
		getRollout  func() *v1beta1.Rollout
		expectPhase v1beta1.RolloutPhase
	}{
		{
			name: "apply an enabled rollout",
			getRollout: func() *v1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Name = "Rollout-demo1"
				obj.Status = v1beta1.RolloutStatus{}
				obj.Spec.Disabled = false
				return obj
			},
			expectPhase: v1beta1.RolloutPhaseInitial,
		},
		{
			name: "disable an working rollout",
			getRollout: func() *v1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Name = "Rollout-demo1"
				obj.Status = v1beta1.RolloutStatus{}
				obj.Spec.Disabled = true
				return obj
			},
			expectPhase: v1beta1.RolloutPhaseDisabled,
		},
		{
			name: "enable an disabled rollout",
			getRollout: func() *v1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Name = "Rollout-demo2"
				obj.Status = v1beta1.RolloutStatus{}
				obj.Spec.Disabled = false
				return obj
			},
			expectPhase: v1beta1.RolloutPhaseInitial,
		},
	}

	t.Run("RolloutStatus test", func(t *testing.T) {
		fc := fake.NewClientBuilder().WithScheme(scheme).
			WithStatusSubresource(&v1beta1.Rollout{}).
			Build()
		r := &RolloutReconciler{
			Client:                fc,
			Scheme:                scheme,
			Recorder:              record.NewFakeRecorder(10),
			finder:                util.NewControllerFinder(fc),
			trafficRoutingManager: trafficrouting.NewTrafficRoutingManager(fc),
		}
		r.canaryManager = &canaryReleaseManager{
			Client:                fc,
			trafficRoutingManager: r.trafficRoutingManager,
			recorder:              r.Recorder,
		}
		for _, cs := range cases {
			rollout := cs.getRollout()
			fc.Create(context.TODO(), rollout)
			_, newStatus, _ := r.calculateRolloutStatus(rollout)
			r.updateRolloutStatusInternal(rollout, *newStatus)
			if cs.expectPhase != newStatus.Phase {
				t.Fatalf("expect phase %s, get %s, for rollout %s", cs.expectPhase, newStatus.Phase, rollout.Name)
			}
		}
	})
}

func TestReconcileCanaryStatusReplicasWhenWorkloadScales(t *testing.T) {
	cases := []struct {
		name          string
		extraWorkload bool
	}{
		{name: "partition"},
		{name: "separate canary workload", extraWorkload: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			rollout := rolloutDemo.DeepCopy()
			rollout.Spec.Strategy.Canary.EnableExtraWorkloadForCanary = tc.extraWorkload
			rollout.Status = v1beta1.RolloutStatus{}
			deployment := deploymentDemo.DeepCopy()
			delete(deployment.Annotations, util.InRolloutProgressingAnnotation)
			stableRS := rsDemo.DeepCopy()
			fc := fake.NewClientBuilder().WithScheme(scheme).
				WithStatusSubresource(rollout, deployment).
				WithObjects(rollout, deployment, stableRS).
				Build()
			r := &RolloutReconciler{Client: fc, finder: util.NewControllerFinder(fc)}
			req := reconcile.Request{NamespacedName: client.ObjectKeyFromObject(rollout)}

			// The first reconciliation moves the Rollout to Healthy. The next sets its canary status.
			_, err := r.Reconcile(ctx, req)
			require.NoError(t, err)
			_, err = r.Reconcile(ctx, req)
			require.NoError(t, err)
			require.NoError(t, fc.Get(ctx, req.NamespacedName, rollout))
			require.Equal(t, v1beta1.RolloutPhaseHealthy, rollout.Status.Phase)
			require.NotNil(t, rollout.Status.CanaryStatus)
			require.Equal(t, utilpointer.Int32(10), rollout.Status.CanaryStatus.Replicas)

			for _, replicas := range []int32{16, 0, 8} {
				previousStatus := rollout.Status.DeepCopy()
				require.NoError(t, fc.Get(ctx, client.ObjectKeyFromObject(deployment), deployment))
				deployment.Spec.Replicas = utilpointer.Int32(replicas)
				deployment.Generation++
				require.NoError(t, fc.Update(ctx, deployment))

				result, err := r.Reconcile(ctx, req)
				require.NoError(t, err)
				require.Positive(t, result.RequeueAfter)
				require.NoError(t, fc.Get(ctx, req.NamespacedName, rollout))
				require.Equal(t, *previousStatus, rollout.Status)

				require.NoError(t, fc.Get(ctx, client.ObjectKeyFromObject(stableRS), stableRS))
				stableRS.Spec.Replicas = utilpointer.Int32(replicas)
				require.NoError(t, fc.Update(ctx, stableRS))
				deployment.Status.ObservedGeneration = deployment.Generation
				require.NoError(t, fc.Status().Update(ctx, deployment))

				result, err = r.Reconcile(ctx, req)
				require.NoError(t, err)
				require.NoError(t, fc.Get(ctx, req.NamespacedName, rollout))
				require.Equal(t, v1beta1.RolloutPhaseHealthy, rollout.Status.Phase)
				require.NotNil(t, rollout.Status.CanaryStatus)
				require.NotNil(t, rollout.Status.CanaryStatus.Replicas)
				require.Equal(t, replicas, *rollout.Status.CanaryStatus.Replicas)
				if tc.extraWorkload && replicas == 0 {
					// Rollout progression still waits for an active stable ReplicaSet.
					require.Positive(t, result.RequeueAfter)
					previousStatus.CanaryStatus.Replicas = utilpointer.Int32(0)
					require.Equal(t, *previousStatus, rollout.Status)
				} else {
					require.Zero(t, result.RequeueAfter)
				}
			}
		})
	}
}
