/*
Copyright 2026 The Kruise Authors.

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

	apps "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/record"
	utilpointer "k8s.io/utils/pointer"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/openkruise/rollouts/api/v1alpha1"
	"github.com/openkruise/rollouts/api/v1beta1"
	"github.com/openkruise/rollouts/pkg/trafficrouting"
	"github.com/openkruise/rollouts/pkg/util"
)

// legacyDeploymentDemoRevision is the canaryRevision a released v0.6.3 controller (k8s.io/api v0.26.3)
// stores in the Rollout status for deploymentDemo. The controller under test is built against a
// newer k8s.io/api, so these tests simulate a status written by the old controller and check that
// upgrading does not look like a new release to the Rollout.
const legacyDeploymentDemoRevision = "88bd5dbfd"

func newHashCompatReconciler(fc client.WithWatch) *RolloutReconciler {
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
	return r
}

func TestWorkloadRevisionMatchesLegacyHash(t *testing.T) {
	fc := fake.NewClientBuilder().WithScheme(scheme).Build()
	dep := deploymentDemo.DeepCopy()
	rs := rsDemo.DeepCopy()
	if err := fc.Create(context.TODO(), dep); err != nil {
		t.Fatal(err)
	}
	if err := fc.Create(context.TODO(), rs); err != nil {
		t.Fatal(err)
	}
	workload, err := util.NewControllerFinder(fc).GetWorkloadForRef(rolloutDemo.DeepCopy())
	if err != nil || workload == nil {
		t.Fatalf("get workload: %v, %v", workload, err)
	}
	if workload.CanaryRevision != legacyDeploymentDemoRevision {
		t.Fatalf("canaryRevision of an unchanged template is %s, a v0.6.3 controller stored %s",
			workload.CanaryRevision, legacyDeploymentDemoRevision)
	}
}

// A Rollout that is idle (Healthy) keeps tracking the workload after the controller is upgraded.
func TestHashCompatIdleRolloutAfterUpgrade(t *testing.T) {
	dep := deploymentDemo.DeepCopy() // generation 2
	delete(dep.Annotations, util.InRolloutProgressingAnnotation)
	rs := rsDemo.DeepCopy()
	rollout := rolloutDemo.DeepCopy()
	rollout.Status = v1beta1.RolloutStatus{
		Phase: v1beta1.RolloutPhaseHealthy,
		CanaryStatus: &v1beta1.CanaryStatus{
			CommonStatus: v1beta1.CommonStatus{
				ObservedWorkloadGeneration: 1, // an older generation of the workload, e.g. before a scale
				ObservedRolloutID:          legacyDeploymentDemoRevision,
				StableRevision:             "pod-template-hash-v1",
				CurrentStepIndex:           int32(len(rollout.Spec.Strategy.GetSteps())),
				CurrentStepState:           v1beta1.CanaryStepStateCompleted,
				RolloutHash:                rollout.Annotations[util.RolloutHashAnnotation],
			},
			CanaryRevision: legacyDeploymentDemoRevision,
		},
	}
	fc := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(rollout, dep, rs, demoConf.DeepCopy()).
		WithStatusSubresource(&v1beta1.Rollout{}).
		Build()
	r := newHashCompatReconciler(fc)

	_, newStatus, err := r.calculateRolloutStatus(rollout)
	if err != nil {
		t.Fatal(err)
	}
	if newStatus.Phase != v1beta1.RolloutPhaseHealthy {
		t.Fatalf("an idle rollout must stay Healthy, got %s", newStatus.Phase)
	}
	if got := newStatus.CanaryStatus.CanaryRevision; got != legacyDeploymentDemoRevision {
		t.Fatalf("canaryRevision must not change, got %s", got)
	}
	// the status only follows the workload while the stored revision matches the computed one
	if got := newStatus.CanaryStatus.ObservedWorkloadGeneration; got != dep.Generation {
		t.Fatalf("observedWorkloadGeneration must follow the workload (%d), got %d: "+
			"the stored revision was not recognised as the current one", dep.Generation, got)
	}
}

// A canary that is mid-way through its steps must carry on after the controller is upgraded,
// not restart from step 1 as a continuous release.
func TestHashCompatMidCanaryAfterUpgrade(t *testing.T) {
	dep1 := deploymentDemo.DeepCopy()
	dep2 := deploymentDemo.DeepCopy()
	dep2.UID = "1ca4d850-9ec3-48bd-84cb-19f2e8cf4180"
	dep2.Name = dep1.Name + "-canary"
	dep2.Labels[util.CanaryDeploymentLabel] = dep1.Name
	dep1.Labels[v1beta1.RolloutIDLabel] = "test-id"
	rs1 := rsDemo.DeepCopy()
	rs2 := rsDemo.DeepCopy()
	rs2.Name = "echoserver-canary-2"
	rs2.OwnerReferences = []metav1.OwnerReference{{
		APIVersion: "apps/v1",
		Kind:       "Deployment",
		Name:       dep2.Name,
		UID:        dep2.UID,
		Controller: utilpointer.Bool(true),
	}}
	rs2.Labels["pod-template-hash"] = "pod-template-hash-v2"
	rs2.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"

	rollout := rolloutDemo.DeepCopy()
	rollout.Status.CanaryStatus.ObservedWorkloadGeneration = 2
	rollout.Status.CanaryStatus.RolloutHash = "f55bvd874d5f2fzvw46bv966x4bwbdv4wx6bd9f7b46ww788954b8z8w29b7wxfd"
	rollout.Status.CanaryStatus.StableRevision = "pod-template-hash-v1"
	rollout.Status.CanaryStatus.CanaryRevision = legacyDeploymentDemoRevision
	rollout.Status.CanaryStatus.CurrentStepIndex = 1
	rollout.Status.CanaryStatus.NextStepIndex = 2
	rollout.Status.CanaryStatus.CurrentStepState = v1beta1.CanaryStepStateUpgrade
	cond := util.GetRolloutCondition(rollout.Status, v1beta1.RolloutConditionProgressing)
	cond.Reason = v1alpha1.ProgressingReasonInRolling
	util.SetRolloutCondition(&rollout.Status, *cond)

	fc := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(rollout, demoConf.DeepCopy()).
		WithStatusSubresource(&v1beta1.Rollout{}).
		Build()
	for _, obj := range []client.Object{rs1, rs2, dep1, dep2, demoService.DeepCopy(), demoIngress.DeepCopy()} {
		_ = fc.Create(context.TODO(), obj)
	}
	r := newHashCompatReconciler(fc)

	newStatus := rollout.Status.DeepCopy()
	if _, err := r.reconcileRolloutProgressing(rollout, newStatus); err != nil {
		t.Fatalf("reconcileRolloutProgressing failed: %s", err)
	}
	cs := newStatus.CanaryStatus
	if cs == nil {
		t.Fatalf("canary status was cleared, the rollout restarted: %s", util.DumpJSON(newStatus))
	}
	if cs.CanaryRevision != legacyDeploymentDemoRevision {
		t.Fatalf("canaryRevision changed to %s", cs.CanaryRevision)
	}
	if cs.CurrentStepIndex != 1 || cs.CurrentStepState != v1beta1.CanaryStepStateUpgrade {
		t.Fatalf("rollout must carry on in step 1/Upgrade, got step %d/%s", cs.CurrentStepIndex, cs.CurrentStepState)
	}
	got := util.GetRolloutCondition(*newStatus, v1beta1.RolloutConditionProgressing)
	if got.Reason != v1alpha1.ProgressingReasonInRolling {
		t.Fatalf("progressing reason must stay %s, got %s", v1alpha1.ProgressingReasonInRolling, got.Reason)
	}
	// the canary workload is still there
	if err := fc.Get(context.TODO(), client.ObjectKey{Name: dep2.Name}, &apps.Deployment{}); err != nil {
		t.Fatalf("canary deployment was removed: %s", err)
	}
}
