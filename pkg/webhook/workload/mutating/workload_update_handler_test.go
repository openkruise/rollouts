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

package mutating

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"testing"

	kruisev1aplphal "github.com/openkruise/kruise-api/apps/v1alpha1"
	kruiseappsv1beta1 "github.com/openkruise/kruise-api/apps/v1beta1"
	"github.com/stretchr/testify/assert"
	addmissionv1 "k8s.io/api/admission/v1"
	v12 "k8s.io/api/admissionregistration/v1"
	apps "k8s.io/api/apps/v1"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/pointer"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	rolloutapi "github.com/openkruise/rollouts/api"
	appsv1alpha1 "github.com/openkruise/rollouts/api/v1alpha1"
	appsv1beta1 "github.com/openkruise/rollouts/api/v1beta1"
	"github.com/openkruise/rollouts/pkg/feature"
	"github.com/openkruise/rollouts/pkg/util"
	utilfeature "github.com/openkruise/rollouts/pkg/util/feature"
	"github.com/openkruise/rollouts/pkg/webhook/util/configuration"
)

var (
	scheme *runtime.Scheme

	deploymentDemo = &apps.Deployment{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "apps/v1",
			Kind:       "Deployment",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "echoserver",
			Labels:      map[string]string{},
			Annotations: map[string]string{},
			UID:         types.UID("281ba6f7-ff28-4779-940b-e966640c201f"),
		},
		Spec: apps.DeploymentSpec{
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					"app": "echoserver",
				},
			},
			Template: v1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"app": "echoserver",
					},
				},
				Spec: v1.PodSpec{
					Containers: []v1.Container{
						{
							Name:  "echoserver",
							Image: "echoserver:v1",
						},
					},
				},
			},
		},
	}

	rsDemo = &apps.ReplicaSet{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "apps/v1",
			Kind:       "ReplicaSet",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: "echoserver-v1",
			Labels: map[string]string{
				"app":               "echoserver",
				"pod-template-hash": "5b494f7bf",
			},
			Annotations: map[string]string{},
			OwnerReferences: []metav1.OwnerReference{
				*metav1.NewControllerRef(deploymentDemo, schema.GroupVersionKind{
					Group:   apps.SchemeGroupVersion.Group,
					Version: apps.SchemeGroupVersion.Version,
					Kind:    "Deployment",
				}),
			},
		},
		Spec: apps.ReplicaSetSpec{
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					"app": "echoserver",
				},
			},
			Replicas: pointer.Int32(5),
			Template: v1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"app": "echoserver",
					},
				},
				Spec: v1.PodSpec{
					Containers: []v1.Container{
						{
							Name:  "echoserver",
							Image: "echoserver:v1",
						},
					},
				},
			},
		},
	}

	rsDemoV2 = &apps.ReplicaSet{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "apps/v1",
			Kind:       "ReplicaSet",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: "echoserver-v2",
			Labels: map[string]string{
				"app":               "echoserver",
				"pod-template-hash": "verision2",
			},
			Annotations: map[string]string{},
			OwnerReferences: []metav1.OwnerReference{
				*metav1.NewControllerRef(deploymentDemo, schema.GroupVersionKind{
					Group:   apps.SchemeGroupVersion.Group,
					Version: apps.SchemeGroupVersion.Version,
					Kind:    "Deployment",
				}),
			},
		},
		Spec: apps.ReplicaSetSpec{
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					"app": "echoserver",
				},
			},
			Replicas: pointer.Int32(5),
			Template: v1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"app": "echoserver",
					},
				},
				Spec: v1.PodSpec{
					Containers: []v1.Container{
						{
							Name:  "echoserver",
							Image: "echoserver:v2",
						},
					},
				},
			},
		},
	}

	cloneSetDemo = &kruisev1aplphal.CloneSet{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "apps.kruise.io/v1alpha1",
			Kind:       "CloneSet",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "echoserver",
			Labels:      map[string]string{},
			Annotations: map[string]string{},
		},
		Spec: kruisev1aplphal.CloneSetSpec{
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					"app": "echoserver",
				},
			},
			Template: v1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"app": "echoserver",
					},
				},
				Spec: v1.PodSpec{
					Containers: []v1.Container{
						{
							Name:  "echoserver",
							Image: "echoserver:v1",
						},
					},
				},
			},
		},
	}

	daemonSetDemo = &kruisev1aplphal.DaemonSet{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "apps.kruise.io/v1alpha1",
			Kind:       "DaemonSet",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "echoserver",
			Labels:      map[string]string{},
			Annotations: map[string]string{},
		},
		Spec: kruisev1aplphal.DaemonSetSpec{
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					"app": "echoserver",
				},
			},

			UpdateStrategy: kruisev1aplphal.DaemonSetUpdateStrategy{
				Type: "RollingUpdate",
				RollingUpdate: &kruisev1aplphal.RollingUpdateDaemonSet{
					Paused:         pointer.Bool(true),
					Partition:      pointer.Int32(10),
					MaxUnavailable: &intstr.IntOrString{Type: intstr.Int, IntVal: 1},
				},
			},
			Template: v1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"app": "echoserver",
					},
				},
				Spec: v1.PodSpec{
					Containers: []v1.Container{
						{
							Name:  "echoserver",
							Image: "echoserver:v1",
						},
					},
				},
			},
		},
		Status: kruisev1aplphal.DaemonSetStatus{
			CurrentNumberScheduled: 10,
			NumberMisscheduled:     0,
			DesiredNumberScheduled: 10,
			NumberReady:            10,
			ObservedGeneration:     1,
			UpdatedNumberScheduled: 10,
			NumberAvailable:        10,
			CollisionCount:         pointer.Int32(1),
		},
	}

	statefulset = &kruiseappsv1beta1.StatefulSet{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "apps.kruise.io/v1beta1",
			Kind:       "StatefulSet",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "echoserver",
			Generation:  32,
			Annotations: map[string]string{},
		},
		Spec: kruiseappsv1beta1.StatefulSetSpec{
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					"app": "test-demo",
				},
			},
			Template: v1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"app": "echoserver",
					},
				},
				Spec: v1.PodSpec{
					Containers: []v1.Container{
						{
							Name:  "echoserver",
							Image: "echoserver:v1",
						},
					},
				},
			},
			Replicas: pointer.Int32(10),
			UpdateStrategy: kruiseappsv1beta1.StatefulSetUpdateStrategy{
				Type: apps.RollingUpdateStatefulSetStrategyType,
				RollingUpdate: &kruiseappsv1beta1.RollingUpdateStatefulSetStrategy{
					MaxUnavailable: &intstr.IntOrString{Type: intstr.String, StrVal: "20%"},
					Partition:      pointer.Int32(7),
				},
			},
		},
		Status: kruiseappsv1beta1.StatefulSetStatus{
			Replicas:           10,
			ReadyReplicas:      10,
			UpdatedReplicas:    3,
			AvailableReplicas:  10,
			ObservedGeneration: 31,
			CurrentRevision:    "test-name-" + "121212",
			UpdateRevision:     "test-name-" + "123123",
		},
	}

	nativeDaemonSetDemo = &apps.DaemonSet{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "apps/v1",
			Kind:       "DaemonSet",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "echoserver",
			Labels:      map[string]string{},
			Annotations: map[string]string{},
		},
		Spec: apps.DaemonSetSpec{
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					"app": "echoserver",
				},
			},
			UpdateStrategy: apps.DaemonSetUpdateStrategy{
				Type: apps.RollingUpdateDaemonSetStrategyType,
				RollingUpdate: &apps.RollingUpdateDaemonSet{
					MaxUnavailable: &intstr.IntOrString{Type: intstr.Int, IntVal: 1},
				},
			},
			Template: v1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"app": "echoserver",
					},
				},
				Spec: v1.PodSpec{
					Containers: []v1.Container{
						{
							Name:  "echoserver",
							Image: "echoserver:v1",
						},
					},
				},
			},
		},
		Status: apps.DaemonSetStatus{
			CurrentNumberScheduled: 10,
			NumberMisscheduled:     0,
			DesiredNumberScheduled: 10,
			NumberReady:            10,
			ObservedGeneration:     1,
			UpdatedNumberScheduled: 10,
			NumberAvailable:        10,
		},
	}

	rolloutDemo = &appsv1beta1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "rollout-demo",
			Labels: map[string]string{},
		},
		Spec: appsv1beta1.RolloutSpec{
			WorkloadRef: appsv1beta1.ObjectRef{
				APIVersion: "apps/v1",
				Kind:       "Deployment",
				Name:       "echoserver",
			},
			Strategy: appsv1beta1.RolloutStrategy{
				Canary: &appsv1beta1.CanaryStrategy{},
			},
		},
	}
)

func init() {
	scheme = runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = rolloutapi.AddToScheme(scheme)
}

func TestHandlerDeployment(t *testing.T) {
	cases := []struct {
		name       string
		getObjs    func() (*apps.Deployment, *apps.Deployment)
		expectObj  func() *apps.Deployment
		getRollout func() *appsv1beta1.Rollout
		getRs      func() []*apps.ReplicaSet
		isError    bool
	}{
		{
			name: "deployment image v1->v2, matched rollout",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				newObj := deploymentDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Spec.Paused = true
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				return rolloutDemo.DeepCopy()
			},
		},
		{
			// Disabling removes the workload annotation first, so a template change admitted now
			// would pause the Deployment and leave it paused once the Rollout is Disabled.
			name: "deployment image v1->v2, matched rollout is being disabled",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				newObj := deploymentDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Status.Phase = appsv1beta1.RolloutPhaseDisabling
				return obj
			},
		},
		{
			name: "deployment restart, feature gate disabled",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				newObj := deploymentDemo.DeepCopy()
				newObj.Spec.Template.Annotations = map[string]string{
					kubernetesRestartedAtAnnotation: "2026-08-14T10:00:00+08:00",
				}
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Annotations = map[string]string{
					kubernetesRestartedAtAnnotation: "2026-08-14T10:00:00+08:00",
				}
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Spec.Paused = true
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				return []*apps.ReplicaSet{rsDemo.DeepCopy()}
			},
			getRollout: func() *appsv1beta1.Rollout {
				return rolloutDemo.DeepCopy()
			},
		},
		{
			name: "deployment restart, feature gate enabled",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				newObj := deploymentDemo.DeepCopy()
				newObj.Spec.Template.Annotations = map[string]string{
					kubernetesRestartedAtAnnotation: "2026-08-14T10:00:00+08:00",
				}
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Annotations = map[string]string{
					kubernetesRestartedAtAnnotation: "2026-08-14T10:00:00+08:00",
				}
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				return []*apps.ReplicaSet{rsDemo.DeepCopy()}
			},
			getRollout: func() *appsv1beta1.Rollout {
				_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.SkipDeploymentRestart) + "=true")
				return rolloutDemo.DeepCopy()
			},
		},
		{
			name: "deployment redeploy, feature gate enabled",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				newObj := deploymentDemo.DeepCopy()
				newObj.Spec.Template.Annotations = map[string]string{
					deploymentRedeployTimestampAnnotation: "1786001193501",
				}
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Annotations = map[string]string{
					deploymentRedeployTimestampAnnotation: "1786001193501",
				}
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				return []*apps.ReplicaSet{rsDemo.DeepCopy()}
			},
			getRollout: func() *appsv1beta1.Rollout {
				_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.SkipDeploymentRestart) + "=true")
				return rolloutDemo.DeepCopy()
			},
		},
		{
			name: "deployment restart with image change, feature gate enabled",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				newObj := deploymentDemo.DeepCopy()
				newObj.Spec.Template.Annotations = map[string]string{
					kubernetesRestartedAtAnnotation: "2026-08-14T10:00:00+08:00",
				}
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Annotations = map[string]string{
					kubernetesRestartedAtAnnotation: "2026-08-14T10:00:00+08:00",
				}
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Spec.Paused = true
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				return []*apps.ReplicaSet{rsDemo.DeepCopy()}
			},
			getRollout: func() *appsv1beta1.Rollout {
				_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.SkipDeploymentRestart) + "=true")
				return rolloutDemo.DeepCopy()
			},
		},
		{
			name: "deployment image v1->v2, matched minready rollout inflates strategy at admission and stays unpaused",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				oldObj.Spec.Strategy.Type = apps.RollingUpdateDeploymentStrategyType
				newObj := deploymentDemo.DeepCopy()
				newObj.Spec.Strategy.Type = apps.RollingUpdateDeploymentStrategyType
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Strategy.Type = apps.RollingUpdateDeploymentStrategyType
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				// P1-6: enrollment snapshots original strategy fields and inflates
				// minReadySeconds/progressDeadline/maxUnavailable synchronously so the
				// native controller never observes the original budget before Initialize.
				obj.Annotations[appsv1beta1.MinReadyOriginalMinReadySecondsAnnotation] = "0"
				obj.Annotations[appsv1beta1.MinReadyOriginalProgressDeadlineSecondsAnnotation] = "600"
				obj.Annotations[appsv1beta1.MinReadyOriginalMaxUnavailableAnnotation] = "25%"
				obj.Spec.Paused = false
				obj.Spec.MinReadySeconds = inflatedMinReadySeconds
				pds := inflatedProgressDeadlineSeconds
				obj.Spec.ProgressDeadlineSeconds = &pds
				maxUnavailable := intstr.FromInt(0)
				obj.Spec.Strategy.RollingUpdate = &apps.RollingUpdateDeployment{MaxUnavailable: &maxUnavailable}
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.MinReadySecondsStrategy) + "=true")
				return rolloutDemo.DeepCopy()
			},
		},
		{
			name: "deployment image v1->v2, no matched rollout",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				newObj := deploymentDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "Deployment",
					Name:       "other",
				}
				return obj
			},
		},
		{
			name: "deployment image v1->v2, no matched rollout, but has in-progress annotation",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				newObj := deploymentDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				newObj.Annotations[util.InRolloutProgressingAnnotation] = "{\"rolloutName\":\"rollouts-demo\"}"
				newObj.Annotations[appsv1alpha1.DeploymentStrategyAnnotation] = "{\"rollingStyle\":\"Partition\",\"rollingUpdate\":{\"maxUnavailable\":\"25%\",\"maxSurge\":\"25%\"},\"paused\":true,\"partition\":1}"
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = "{\"rolloutName\":\"rollouts-demo\"}"
				obj.Annotations[appsv1alpha1.DeploymentStrategyAnnotation] = "{\"rollingStyle\":\"Partition\",\"rollingUpdate\":{\"maxUnavailable\":\"25%\",\"maxSurge\":\"25%\"},\"paused\":true,\"partition\":1}"
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "Deployment",
					Name:       "other",
				}
				return obj
			},
		},
		{
			name: "deployment image v2->v3, matched rollout, but multiple rss",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				oldObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				newObj := deploymentDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v3"
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v3"
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs1 := rsDemo.DeepCopy()
				rs2 := rsDemo.DeepCopy()
				rs2.Name = "echoserver-v2"
				rs2.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return []*apps.ReplicaSet{rs1, rs2}
			},
			getRollout: func() *appsv1beta1.Rollout {
				demo := rolloutDemo.DeepCopy()
				demo.Spec.Strategy.Canary = &appsv1beta1.CanaryStrategy{
					TrafficRoutings: []appsv1beta1.TrafficRoutingRef{
						{
							Service: "echoserver",
							Ingress: &appsv1beta1.IngressTrafficRouting{
								Name: "echoserver",
							},
						},
					},
				}
				return demo
			},
		},
		{
			name: "set deployment paused = false, matched rollout, in progressing, reject",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				oldObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				oldObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				oldObj.Spec.Paused = true
				newObj := deploymentDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				newObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				newObj.Spec.Paused = false
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				obj.Spec.Paused = true
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				return rolloutDemo.DeepCopy()
			},
		},
		{
			name: "deployment restart during partition rollout does not pause batch strategy",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				oldObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				oldObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				oldObj.Annotations[appsv1alpha1.DeploymentStrategyAnnotation] = `{"rollingStyle":"Partition","rollingUpdate":{"maxUnavailable":"25%","maxSurge":"25%"},"partition":1}`
				oldObj.Spec.Paused = true
				oldObj.Spec.Strategy.Type = apps.RecreateDeploymentStrategyType

				newObj := oldObj.DeepCopy()
				newObj.Spec.Template.Annotations = map[string]string{
					kubernetesRestartedAtAnnotation: "2026-08-19T10:00:00+08:00",
				}
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Spec.Template.Annotations = map[string]string{
					kubernetesRestartedAtAnnotation: "2026-08-19T10:00:00+08:00",
				}
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				obj.Annotations[appsv1alpha1.DeploymentStrategyAnnotation] = `{"rollingStyle":"Partition","rollingUpdate":{"maxUnavailable":"25%","maxSurge":"25%"},"partition":1}`
				obj.Spec.Paused = true
				obj.Spec.Strategy.Type = apps.RecreateDeploymentStrategyType
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				return []*apps.ReplicaSet{rsDemo.DeepCopy()}
			},
			getRollout: func() *appsv1beta1.Rollout {
				_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.SkipDeploymentRestart) + "=true")
				return rolloutDemo.DeepCopy()
			},
		},
		{
			name: "minready deployment in progressing skips recreate mutation",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				oldObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				oldObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				newObj := oldObj.DeepCopy()
				newObj.Spec.Paused = false
				newObj.Spec.Strategy.Type = apps.RollingUpdateDeploymentStrategyType
				newObj.Spec.Strategy.RollingUpdate = &apps.RollingUpdateDeployment{
					MaxUnavailable: &intstr.IntOrString{Type: intstr.Int, IntVal: 2},
					MaxSurge:       &intstr.IntOrString{Type: intstr.Int, IntVal: 0},
				}
				newObj.Annotations[appsv1alpha1.DeploymentStrategyAnnotation] = `{"rollingStyle":"Partition"}`
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				obj.Spec.Paused = false
				obj.Spec.Strategy.Type = apps.RollingUpdateDeploymentStrategyType
				obj.Spec.Strategy.RollingUpdate = &apps.RollingUpdateDeployment{
					MaxUnavailable: &intstr.IntOrString{Type: intstr.Int, IntVal: 2},
					MaxSurge:       &intstr.IntOrString{Type: intstr.Int, IntVal: 0},
				}
				obj.Annotations[appsv1alpha1.DeploymentStrategyAnnotation] = `{"rollingStyle":"Partition"}`
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.MinReadySecondsStrategy) + "=true")
				return rolloutDemo.DeepCopy()
			},
		},
		{
			name: "minready deployment in progressing without strategy annotation keeps deployment unpaused",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				oldObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				oldObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				newObj := oldObj.DeepCopy()
				newObj.Spec.Paused = false
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				obj.Spec.Paused = false
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.MinReadySecondsStrategy) + "=true")
				return rolloutDemo.DeepCopy()
			},
		},
		{
			name: "minready continuous release refreshes original availability annotations",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				oldObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				oldObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				oldObj.Annotations[appsv1beta1.MinReadyOriginalMinReadySecondsAnnotation] = "7"
				oldObj.Annotations[appsv1beta1.MinReadyOriginalProgressDeadlineSecondsAnnotation] = "60"
				oldObj.Annotations[appsv1beta1.MinReadyOriginalMaxUnavailableAnnotation] = "25%"
				oldObj.Spec.Paused = false
				oldObj.Spec.Strategy.Type = apps.RollingUpdateDeploymentStrategyType
				maxUnavailable := intstr.FromInt(0)
				oldObj.Spec.Strategy.RollingUpdate = &apps.RollingUpdateDeployment{MaxUnavailable: &maxUnavailable}
				oldObj.Spec.MinReadySeconds = inflatedMinReadySeconds
				inflatedPDS := inflatedProgressDeadlineSeconds
				oldObj.Spec.ProgressDeadlineSeconds = &inflatedPDS

				newObj := oldObj.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v3"
				newObj.Spec.MinReadySeconds = 9
				newObj.Spec.ProgressDeadlineSeconds = pointer.Int32(90)
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v3"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				obj.Annotations[appsv1beta1.MinReadyOriginalMinReadySecondsAnnotation] = "9"
				obj.Annotations[appsv1beta1.MinReadyOriginalProgressDeadlineSecondsAnnotation] = "90"
				obj.Annotations[appsv1beta1.MinReadyOriginalMaxUnavailableAnnotation] = "25%"
				obj.Spec.Paused = false
				obj.Spec.Strategy.Type = apps.RollingUpdateDeploymentStrategyType
				maxUnavailable := intstr.FromInt(0)
				obj.Spec.Strategy.RollingUpdate = &apps.RollingUpdateDeployment{MaxUnavailable: &maxUnavailable}
				obj.Spec.MinReadySeconds = inflatedMinReadySeconds
				inflatedPDS := inflatedProgressDeadlineSeconds
				obj.Spec.ProgressDeadlineSeconds = &inflatedPDS
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.MinReadySecondsStrategy) + "=true")
				return rolloutDemo.DeepCopy()
			},
		},
		{
			name: "minready continuous release refreshes original maxUnavailable annotation",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				oldObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				oldObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				oldObj.Annotations[appsv1beta1.MinReadyOriginalMinReadySecondsAnnotation] = "7"
				oldObj.Annotations[appsv1beta1.MinReadyOriginalProgressDeadlineSecondsAnnotation] = "60"
				oldObj.Annotations[appsv1beta1.MinReadyOriginalMaxUnavailableAnnotation] = "25%"
				oldObj.Spec.Paused = false
				oldObj.Spec.Strategy.Type = apps.RollingUpdateDeploymentStrategyType
				maxUnavailable := intstr.FromInt(0)
				oldObj.Spec.Strategy.RollingUpdate = &apps.RollingUpdateDeployment{MaxUnavailable: &maxUnavailable}
				oldObj.Spec.MinReadySeconds = inflatedMinReadySeconds
				inflatedPDS := inflatedProgressDeadlineSeconds
				oldObj.Spec.ProgressDeadlineSeconds = &inflatedPDS

				newObj := oldObj.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v3"
				newMaxUnavailable := intstr.FromInt(2)
				newObj.Spec.Strategy.RollingUpdate.MaxUnavailable = &newMaxUnavailable
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v3"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				obj.Annotations[appsv1beta1.MinReadyOriginalMinReadySecondsAnnotation] = "7"
				obj.Annotations[appsv1beta1.MinReadyOriginalProgressDeadlineSecondsAnnotation] = "60"
				obj.Annotations[appsv1beta1.MinReadyOriginalMaxUnavailableAnnotation] = "2"
				obj.Spec.Paused = false
				obj.Spec.Strategy.Type = apps.RollingUpdateDeploymentStrategyType
				maxUnavailable := intstr.FromInt(0)
				obj.Spec.Strategy.RollingUpdate = &apps.RollingUpdateDeployment{MaxUnavailable: &maxUnavailable}
				obj.Spec.MinReadySeconds = inflatedMinReadySeconds
				inflatedPDS := inflatedProgressDeadlineSeconds
				obj.Spec.ProgressDeadlineSeconds = &inflatedPDS
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.MinReadySecondsStrategy) + "=true")
				return rolloutDemo.DeepCopy()
			},
		},
		{
			name: "minready controller maxUnavailable advancement is preserved",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				oldObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				oldObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				oldObj.Annotations[appsv1beta1.MinReadyOriginalMinReadySecondsAnnotation] = "7"
				oldObj.Annotations[appsv1beta1.MinReadyOriginalProgressDeadlineSecondsAnnotation] = "60"
				oldObj.Annotations[appsv1beta1.MinReadyOriginalMaxUnavailableAnnotation] = "25%"
				oldObj.Spec.Paused = false
				oldObj.Spec.Strategy.Type = apps.RollingUpdateDeploymentStrategyType
				maxUnavailable := intstr.FromInt(0)
				oldObj.Spec.Strategy.RollingUpdate = &apps.RollingUpdateDeployment{MaxUnavailable: &maxUnavailable}
				oldObj.Spec.MinReadySeconds = inflatedMinReadySeconds
				inflatedPDS := inflatedProgressDeadlineSeconds
				oldObj.Spec.ProgressDeadlineSeconds = &inflatedPDS

				newObj := oldObj.DeepCopy()
				nextMaxUnavailable := intstr.FromInt(1)
				newObj.Spec.Strategy.RollingUpdate.MaxUnavailable = &nextMaxUnavailable
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				obj.Annotations[appsv1beta1.MinReadyOriginalMinReadySecondsAnnotation] = "7"
				obj.Annotations[appsv1beta1.MinReadyOriginalProgressDeadlineSecondsAnnotation] = "60"
				obj.Annotations[appsv1beta1.MinReadyOriginalMaxUnavailableAnnotation] = "25%"
				obj.Spec.Paused = false
				obj.Spec.Strategy.Type = apps.RollingUpdateDeploymentStrategyType
				maxUnavailable := intstr.FromInt(1)
				obj.Spec.Strategy.RollingUpdate = &apps.RollingUpdateDeployment{MaxUnavailable: &maxUnavailable}
				obj.Spec.MinReadySeconds = inflatedMinReadySeconds
				inflatedPDS := inflatedProgressDeadlineSeconds
				obj.Spec.ProgressDeadlineSeconds = &inflatedPDS
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.MinReadySecondsStrategy) + "=true")
				return rolloutDemo.DeepCopy()
			},
		},
		{
			name: "minready progressing deployment keeps minready flow after feature gate disabled",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				oldObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				oldObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				oldObj.Annotations[appsv1beta1.MinReadyOriginalMinReadySecondsAnnotation] = "7"
				oldObj.Annotations[appsv1beta1.MinReadyOriginalProgressDeadlineSecondsAnnotation] = "60"
				oldObj.Annotations[appsv1beta1.MinReadyOriginalMaxUnavailableAnnotation] = "25%"
				oldObj.Spec.Paused = false
				oldObj.Spec.Strategy.Type = apps.RollingUpdateDeploymentStrategyType
				maxUnavailable := intstr.FromInt(0)
				oldObj.Spec.Strategy.RollingUpdate = &apps.RollingUpdateDeployment{MaxUnavailable: &maxUnavailable}
				oldObj.Spec.MinReadySeconds = inflatedMinReadySeconds
				inflatedPDS := inflatedProgressDeadlineSeconds
				oldObj.Spec.ProgressDeadlineSeconds = &inflatedPDS

				newObj := oldObj.DeepCopy()
				newObj.Spec.Paused = true
				newObj.Spec.Strategy.Type = apps.RecreateDeploymentStrategyType
				newObj.Spec.Strategy.RollingUpdate = nil
				newObj.Spec.MinReadySeconds = 3
				newObj.Spec.ProgressDeadlineSeconds = pointer.Int32(30)
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":false}`
				obj.Annotations[appsv1beta1.MinReadyOriginalMinReadySecondsAnnotation] = "7"
				obj.Annotations[appsv1beta1.MinReadyOriginalProgressDeadlineSecondsAnnotation] = "60"
				obj.Annotations[appsv1beta1.MinReadyOriginalMaxUnavailableAnnotation] = "25%"
				obj.Spec.Paused = false
				obj.Spec.Strategy.Type = apps.RollingUpdateDeploymentStrategyType
				maxUnavailable := intstr.FromInt(0)
				obj.Spec.Strategy.RollingUpdate = &apps.RollingUpdateDeployment{MaxUnavailable: &maxUnavailable}
				obj.Spec.MinReadySeconds = inflatedMinReadySeconds
				inflatedPDS := inflatedProgressDeadlineSeconds
				obj.Spec.ProgressDeadlineSeconds = &inflatedPDS
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.MinReadySecondsStrategy) + "=false")
				return rolloutDemo.DeepCopy()
			},
		},
		{
			name: "set deployment paused = false, matched rollout, in finalising, allow",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				oldObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				oldObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":true}`
				oldObj.Spec.Paused = true
				newObj := deploymentDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				newObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":true}`
				newObj.Spec.Paused = false
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo","RolloutDone":true}`
				obj.Spec.Paused = true
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				return obj
			},
		},
		{
			name: "rolloutId and podTemplateSpec changed",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				newObj := deploymentDemo.DeepCopy()
				newObj.Annotations[appsv1beta1.RolloutIDLabel] = "v2"
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Spec.Paused = true
				obj.Annotations[appsv1beta1.RolloutIDLabel] = "v2"
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				return obj
			},
		},
		{
			name: "rolloutId change, and podTemplateSpec no change",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				newObj := deploymentDemo.DeepCopy()
				newObj.Annotations[appsv1beta1.RolloutIDLabel] = "v1-alpha1"
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Spec.Paused = true
				obj.Annotations[appsv1beta1.RolloutIDLabel] = "v1-alpha1"
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				return obj
			},
		},
		{
			name: "rolloutId no change, and podTemplateSpec change",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				oldObj.Annotations[appsv1beta1.RolloutIDLabel] = "v1"
				newObj := deploymentDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				newObj.Annotations[appsv1beta1.RolloutIDLabel] = "v1"
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[appsv1beta1.RolloutIDLabel] = "v1"
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				return obj
			},
		},
		{
			name: "bluegreen: normal release",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				newObj := deploymentDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Spec.Paused = true
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				return []*apps.ReplicaSet{rs}
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.Strategy.BlueGreen = &appsv1beta1.BlueGreenStrategy{}
				return obj
			},
			isError: false,
		},
		{
			name: "bluegreen: rollback",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				oldObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				oldObj.Annotations[appsv1beta1.OriginalDeploymentStrategyAnnotation] = `{"MaxSurge":"25%", "MaxUnavailable":"25%"}`
				oldObj.Labels[appsv1alpha1.DeploymentStableRevisionLabel] = "5b494f7bf"
				oldObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				newObj := deploymentDemo.DeepCopy()
				newObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				newObj.Annotations[appsv1beta1.OriginalDeploymentStrategyAnnotation] = `{"MaxSurge":"25%", "MaxUnavailable":"25%"}`
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v1"
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v1"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Annotations[appsv1beta1.OriginalDeploymentStrategyAnnotation] = `{"MaxSurge":"25%", "MaxUnavailable":"25%"}`
				obj.Spec.Paused = true
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				rs2 := rsDemoV2.DeepCopy()
				return []*apps.ReplicaSet{rs, rs2}
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.Strategy.BlueGreen = &appsv1beta1.BlueGreenStrategy{}
				return obj
			},
			isError: false,
		},
		{
			name: "bluegreen: successive release",
			getObjs: func() (*apps.Deployment, *apps.Deployment) {
				oldObj := deploymentDemo.DeepCopy()
				oldObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				oldObj.Annotations[appsv1beta1.OriginalDeploymentStrategyAnnotation] = `{"MaxSurge":"25%", "MaxUnavailable":"25%"}`
				oldObj.Labels[appsv1alpha1.DeploymentStableRevisionLabel] = "5b494f7bf"
				oldObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				newObj := deploymentDemo.DeepCopy()
				newObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				newObj.Annotations[appsv1beta1.OriginalDeploymentStrategyAnnotation] = `{"MaxSurge":"25%", "MaxUnavailable":"25%"}`
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v3"
				return oldObj, newObj
			},
			expectObj: func() *apps.Deployment {
				obj := deploymentDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v3"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Annotations[appsv1beta1.OriginalDeploymentStrategyAnnotation] = `{"MaxSurge":"25%", "MaxUnavailable":"25%"}`
				obj.Spec.Paused = true
				return obj
			},
			getRs: func() []*apps.ReplicaSet {
				rs := rsDemo.DeepCopy()
				rs2 := rsDemoV2.DeepCopy()
				return []*apps.ReplicaSet{rs, rs2}
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.Strategy.BlueGreen = &appsv1beta1.BlueGreenStrategy{}
				return obj
			},
			isError: false,
		},
	}

	decoder := admission.NewDecoder(scheme)
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.MinReadySecondsStrategy) + "=false")
			_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.SkipDeploymentRestart) + "=false")
			client := fake.NewClientBuilder().WithScheme(scheme).Build()
			h := WorkloadHandler{
				Client:  client,
				Decoder: decoder,
				Finder:  util.NewControllerFinder(client),
			}
			rollout := cs.getRollout()
			if err := client.Create(context.TODO(), rollout); err != nil {
				t.Errorf(err.Error())
			}
			for _, rs := range cs.getRs() {
				if err := client.Create(context.TODO(), rs); err != nil {
					t.Errorf(err.Error())
				}
			}

			oldObj, newObj := cs.getObjs()
			_, err := h.handleDeployment(newObj, oldObj)
			if cs.isError {
				if err == nil {
					t.Fatal("handlerDeployment failed")
				}
				return //no need to check again
			} else if !cs.isError && err != nil {
				t.Fatalf(err.Error())
			}
			delete(newObj.Labels, appsv1alpha1.DeploymentStableRevisionLabel)
			if !reflect.DeepEqual(newObj, cs.expectObj()) {
				t.Fatalf("handlerDeployment failed, and expect(%s) new(%s)", util.DumpJSON(cs.expectObj()), util.DumpJSON(newObj))
			}
		})
	}
}

func TestIsDeploymentRestartOnly(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(oldObj, newObj *apps.Deployment)
		expected bool
	}{
		{
			name: "restart annotation only",
			mutate: func(_, newObj *apps.Deployment) {
				newObj.Spec.Template.Annotations = map[string]string{
					kubernetesRestartedAtAnnotation: "2026-08-14T10:00:00+08:00",
				}
			},
			expected: true,
		},
		{
			name: "redeploy timestamp annotation only",
			mutate: func(_, newObj *apps.Deployment) {
				newObj.Spec.Template.Annotations = map[string]string{
					deploymentRedeployTimestampAnnotation: "1786001193501",
				}
			},
			expected: true,
		},
		{
			name: "both restart annotations",
			mutate: func(_, newObj *apps.Deployment) {
				newObj.Spec.Template.Annotations = map[string]string{
					kubernetesRestartedAtAnnotation:       "2026-08-14T10:00:00+08:00",
					deploymentRedeployTimestampAnnotation: "1786001193501",
				}
			},
			expected: true,
		},
		{
			name: "restart annotation and image",
			mutate: func(_, newObj *apps.Deployment) {
				newObj.Spec.Template.Annotations = map[string]string{
					kubernetesRestartedAtAnnotation: "2026-08-14T10:00:00+08:00",
				}
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
			},
			expected: false,
		},
		{
			name: "restart annotation and rollout ID",
			mutate: func(oldObj, newObj *apps.Deployment) {
				oldObj.Annotations[appsv1beta1.RolloutIDLabel] = "release-1"
				newObj.Annotations[appsv1beta1.RolloutIDLabel] = "release-2"
				newObj.Spec.Template.Annotations = map[string]string{
					kubernetesRestartedAtAnnotation: "2026-08-14T10:00:00+08:00",
				}
			},
			expected: false,
		},
		{
			name: "redeploy annotation and image",
			mutate: func(_, newObj *apps.Deployment) {
				newObj.Spec.Template.Annotations = map[string]string{
					deploymentRedeployTimestampAnnotation: "1786001193501",
				}
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
			},
			expected: false,
		},
		{
			name: "unrelated pod template annotation",
			mutate: func(_, newObj *apps.Deployment) {
				newObj.Spec.Template.Annotations = map[string]string{
					"checksum/config": "new-value",
				}
			},
			expected: false,
		},
		{
			name:     "no restart annotation change",
			mutate:   func(_, _ *apps.Deployment) {},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			oldObj := deploymentDemo.DeepCopy()
			newObj := deploymentDemo.DeepCopy()
			tt.mutate(oldObj, newObj)
			assert.Equal(t, tt.expected, isDeploymentRestartOnly(oldObj, newObj))
		})
	}
}

func TestShouldSkipDeploymentRestart(t *testing.T) {
	oldObj := deploymentDemo.DeepCopy()
	newObj := deploymentDemo.DeepCopy()
	newObj.Spec.Template.Annotations = map[string]string{
		kubernetesRestartedAtAnnotation: "2026-08-19T10:00:00+08:00",
	}

	_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.SkipDeploymentRestart) + "=true")
	t.Cleanup(func() {
		_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.SkipDeploymentRestart) + "=false")
	})
	assert.True(t, shouldSkipDeploymentRestart(oldObj, newObj))

	newObj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
	assert.False(t, shouldSkipDeploymentRestart(oldObj, newObj))
}

func TestIsMinReadySecondsStrategy(t *testing.T) {
	rollout := rolloutDemo.DeepCopy()
	deployment := deploymentDemo.DeepCopy()
	if deployment.Annotations == nil {
		deployment.Annotations = map[string]string{}
	}
	_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.MinReadySecondsStrategy) + "=false")
	if isMinReadySecondsStrategy(rollout, deployment) {
		t.Fatalf("skip returned true while feature gate is disabled")
	}
	deployment.Annotations[appsv1alpha1.DeploymentStrategyAnnotation] = `{"rollingStyle":"Partition"}`
	if isMinReadySecondsStrategy(rollout, deployment) {
		t.Fatalf("skip returned true for legacy strategy annotation without MinReady original annotations")
	}
	deployment.Annotations[appsv1beta1.MinReadyOriginalMinReadySecondsAnnotation] = "0"
	deployment.Annotations[appsv1beta1.MinReadyOriginalProgressDeadlineSecondsAnnotation] = "600"
	deployment.Annotations[appsv1beta1.MinReadyOriginalMaxUnavailableAnnotation] = "25%"
	if !isMinReadySecondsStrategy(rollout, deployment) {
		t.Fatalf("skip returned false for in-progress MinReady Deployment with original annotations")
	}
	delete(deployment.Annotations, appsv1alpha1.DeploymentStrategyAnnotation)
	for _, key := range appsv1beta1.MinReadyOriginalAnnotations {
		delete(deployment.Annotations, key)
	}
	_ = utilfeature.DefaultMutableFeatureGate.Set(string(feature.MinReadySecondsStrategy) + "=true")
	if !isMinReadySecondsStrategy(rollout, deployment) {
		t.Fatalf("skip returned false for MinReadySeconds with feature gate enabled")
	}
	rollout.Spec.Strategy.Canary.EnableExtraWorkloadForCanary = true
	if isMinReadySecondsStrategy(rollout, deployment) {
		t.Fatalf("skip returned true for canary-style rollout")
	}
}

// inflatedMinReadyDeployment returns a Deployment in a healthy inflated MinReady
// state: RollingUpdate, unpaused, with original-strategy annotations present.
func inflatedMinReadyDeployment() *apps.Deployment {
	pds := inflatedProgressDeadlineSeconds
	maxUnavailable := intstr.FromInt(0)
	return &apps.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Annotations: map[string]string{
				appsv1beta1.MinReadyOriginalMinReadySecondsAnnotation:         "0",
				appsv1beta1.MinReadyOriginalProgressDeadlineSecondsAnnotation: "600",
				appsv1beta1.MinReadyOriginalMaxUnavailableAnnotation:          "25%",
			},
		},
		Spec: apps.DeploymentSpec{
			Paused:                  false,
			MinReadySeconds:         inflatedMinReadySeconds,
			ProgressDeadlineSeconds: &pds,
			Strategy: apps.DeploymentStrategy{
				Type:          apps.RollingUpdateDeploymentStrategyType,
				RollingUpdate: &apps.RollingUpdateDeployment{MaxUnavailable: &maxUnavailable},
			},
		},
	}
}

// TestEnforceMinReadyInflation covers P0-2: while a MinReady rollout is
// progressing, the webhook must re-assert the core invariants (RollingUpdate,
// unpaused, non-nil rollingUpdate, inflated availability fields) so a
// GitOps/manual drift is rejected at admission time rather than only surfacing
// later in the controller.
func TestEnforceMinReadyInflation(t *testing.T) {
	t.Run("no MinReady annotations leaves object untouched", func(t *testing.T) {
		d := &apps.Deployment{Spec: apps.DeploymentSpec{Strategy: apps.DeploymentStrategy{Type: apps.RecreateDeploymentStrategyType}}}
		if enforceMinReadyInflation(d, nil) {
			t.Fatalf("expected no modification without MinReady annotations")
		}
		if d.Spec.Strategy.Type != apps.RecreateDeploymentStrategyType {
			t.Fatalf("strategy type changed unexpectedly: %s", d.Spec.Strategy.Type)
		}
	})

	t.Run("healthy inflated state is not modified", func(t *testing.T) {
		d := inflatedMinReadyDeployment()
		if enforceMinReadyInflation(d, nil) {
			t.Fatalf("expected no modification for an already-inflated healthy deployment")
		}
	})

	t.Run("strategy type drift to Recreate is rewritten", func(t *testing.T) {
		d := inflatedMinReadyDeployment()
		d.Spec.Strategy.Type = apps.RecreateDeploymentStrategyType
		if !enforceMinReadyInflation(d, nil) {
			t.Fatalf("expected modification for strategy type drift")
		}
		if d.Spec.Strategy.Type != apps.RollingUpdateDeploymentStrategyType {
			t.Fatalf("strategy type not restored to RollingUpdate: %s", d.Spec.Strategy.Type)
		}
	})

	t.Run("paused drift is reverted", func(t *testing.T) {
		d := inflatedMinReadyDeployment()
		d.Spec.Paused = true
		if !enforceMinReadyInflation(d, nil) {
			t.Fatalf("expected modification for paused drift")
		}
		if d.Spec.Paused {
			t.Fatalf("paused not reverted to false")
		}
	})

	t.Run("nil rollingUpdate is restored", func(t *testing.T) {
		d := inflatedMinReadyDeployment()
		d.Spec.Strategy.RollingUpdate = nil
		if !enforceMinReadyInflation(d, nil) {
			t.Fatalf("expected modification for nil rollingUpdate")
		}
		if d.Spec.Strategy.RollingUpdate == nil {
			t.Fatalf("rollingUpdate not restored")
		}
	})

	t.Run("nil rollingUpdate is restored from previous rollingUpdate", func(t *testing.T) {
		previous := inflatedMinReadyDeployment()
		maxUnavailable := intstr.FromInt(2)
		maxSurge := intstr.FromInt(1)
		previous.Spec.Strategy.RollingUpdate = &apps.RollingUpdateDeployment{
			MaxUnavailable: &maxUnavailable,
			MaxSurge:       &maxSurge,
		}
		d := previous.DeepCopy()
		d.Spec.Strategy.Type = apps.RecreateDeploymentStrategyType
		d.Spec.Strategy.RollingUpdate = nil
		if !enforceMinReadyInflation(d, previous) {
			t.Fatalf("expected modification for nil rollingUpdate")
		}
		if unavailable := d.Spec.Strategy.RollingUpdate.MaxUnavailable; unavailable == nil || unavailable.IntVal != 2 {
			t.Fatalf("maxUnavailable not restored from previous: %v", unavailable)
		}
		if surge := d.Spec.Strategy.RollingUpdate.MaxSurge; surge == nil || surge.IntVal != 1 {
			t.Fatalf("maxSurge not restored from previous: %v", surge)
		}
	})

	t.Run("controller-owned maxUnavailable advancement is preserved", func(t *testing.T) {
		d := inflatedMinReadyDeployment()
		maxUnavailable := intstr.FromInt(2)
		d.Spec.Strategy.RollingUpdate.MaxUnavailable = &maxUnavailable
		if enforceMinReadyInflation(d, nil) {
			t.Fatalf("expected no modification for maxUnavailable advancement")
		}
		if unavailable := d.Spec.Strategy.RollingUpdate.MaxUnavailable; unavailable == nil || unavailable.IntVal != 2 {
			t.Fatalf("maxUnavailable not preserved: %v", unavailable)
		}
	})

	t.Run("deflated fields are re-inflated", func(t *testing.T) {
		d := inflatedMinReadyDeployment()
		d.Spec.MinReadySeconds = 5
		d.Spec.ProgressDeadlineSeconds = pointer.Int32(600)
		if !enforceMinReadyInflation(d, nil) {
			t.Fatalf("expected modification for deflated fields")
		}
		if d.Spec.MinReadySeconds != inflatedMinReadySeconds {
			t.Fatalf("minReadySeconds not re-inflated: %d", d.Spec.MinReadySeconds)
		}
		if d.Spec.ProgressDeadlineSeconds == nil || *d.Spec.ProgressDeadlineSeconds != inflatedProgressDeadlineSeconds {
			t.Fatalf("progressDeadlineSeconds not re-inflated: %v", d.Spec.ProgressDeadlineSeconds)
		}
	})
}

func TestHandlerCloneSet(t *testing.T) {
	cases := []struct {
		name       string
		getObjs    func() (*kruisev1aplphal.CloneSet, *kruisev1aplphal.CloneSet)
		expectObj  func() *kruisev1aplphal.CloneSet
		getRollout func() *appsv1beta1.Rollout
		isError    bool
	}{
		{
			name: "cloneSet image v1->v2, matched rollout",
			getObjs: func() (*kruisev1aplphal.CloneSet, *kruisev1aplphal.CloneSet) {
				oldObj := cloneSetDemo.DeepCopy()
				newObj := cloneSetDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *kruisev1aplphal.CloneSet {
				obj := cloneSetDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Spec.UpdateStrategy.Partition = &intstr.IntOrString{Type: intstr.String, StrVal: "100%"}
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps.kruise.io/v1alpha1",
					Kind:       "CloneSet",
					Name:       "echoserver",
				}
				return obj
			},
		},
	}

	decoder := admission.NewDecoder(scheme)
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			client := fake.NewClientBuilder().WithScheme(scheme).Build()
			h := WorkloadHandler{
				Client:  client,
				Decoder: decoder,
				Finder:  util.NewControllerFinder(client),
			}
			rollout := cs.getRollout()
			if err := client.Create(context.TODO(), rollout); err != nil {
				t.Errorf(err.Error())
			}

			oldObj, newObj := cs.getObjs()
			_, err := h.handleCloneSet(newObj, oldObj)
			if cs.isError && err == nil {
				t.Fatal("handlerCloneSet failed")
			} else if !cs.isError && err != nil {
				t.Fatalf(err.Error())
			}
			if !reflect.DeepEqual(newObj, cs.expectObj()) {
				by, _ := json.Marshal(newObj)
				t.Fatalf("handlerCloneSet failed, and new(%s)", string(by))
			}
		})
	}
}

func TestHandlerDaemonSet(t *testing.T) {
	cases := []struct {
		name       string
		getObjs    func() (*kruisev1aplphal.DaemonSet, *kruisev1aplphal.DaemonSet)
		expectObj  func() *kruisev1aplphal.DaemonSet
		getRollout func() *appsv1beta1.Rollout
		isError    bool
	}{
		{
			name: "daemonSet image v1->v2, matched rollout",
			getObjs: func() (*kruisev1aplphal.DaemonSet, *kruisev1aplphal.DaemonSet) {
				oldObj := daemonSetDemo.DeepCopy()
				newObj := daemonSetDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *kruisev1aplphal.DaemonSet {
				obj := daemonSetDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Spec.UpdateStrategy.RollingUpdate.Partition = pointer.Int32(math.MaxInt16)
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps.kruise.io/v1alpha1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				return obj
			},
		},
	}

	decoder := admission.NewDecoder(scheme)
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			client := fake.NewClientBuilder().WithScheme(scheme).Build()
			h := WorkloadHandler{
				Client:  client,
				Decoder: decoder,
				Finder:  util.NewControllerFinder(client),
			}
			rollout := cs.getRollout()
			if err := client.Create(context.TODO(), rollout); err != nil {
				t.Errorf(err.Error())
			}

			oldObj, newObj := cs.getObjs()
			_, err := h.handleDaemonSet(newObj, oldObj)
			if cs.isError && err == nil {
				t.Fatal("handlerDaemonSet failed")
			} else if !cs.isError && err != nil {
				t.Fatalf(err.Error())
			}
			if !reflect.DeepEqual(newObj, cs.expectObj()) {
				by, _ := json.Marshal(newObj)
				t.Fatalf("handlerDaemonSet failed, and new(%s)", string(by))
			}
		})
	}
}

func TestHandlerNativeDaemonSet(t *testing.T) {
	cases := []struct {
		name       string
		getObjs    func() (*apps.DaemonSet, *apps.DaemonSet)
		expectObj  func() *apps.DaemonSet
		getRollout func() *appsv1beta1.Rollout
		isError    bool
	}{
		{
			name: "native daemonSet image v1->v2, matched rollout",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Annotations[util.DaemonSetOriginalUpdateStrategy] = string(apps.RollingUpdateDaemonSetStrategyType)
				obj.Spec.UpdateStrategy.Type = apps.OnDeleteDaemonSetStrategyType
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				return obj
			},
		},
		{
			name: "native daemonSet no change, matched rollout",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				return obj
			},
		},
		{
			name: "native daemonSet rolloutID change, no template change",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				oldObj.Annotations[appsv1beta1.RolloutIDLabel] = "old-id"
				newObj.Annotations[appsv1beta1.RolloutIDLabel] = "new-id"
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Annotations[appsv1beta1.RolloutIDLabel] = "new-id"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Annotations[util.DaemonSetOriginalUpdateStrategy] = string(apps.RollingUpdateDaemonSetStrategyType)
				obj.Spec.UpdateStrategy.Type = apps.OnDeleteDaemonSetStrategyType
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				return obj
			},
		},
		{
			name: "native daemonSet rolloutID no change, template change",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				oldObj.Annotations[appsv1beta1.RolloutIDLabel] = "same-id"
				newObj.Annotations[appsv1beta1.RolloutIDLabel] = "same-id"
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Annotations[appsv1beta1.RolloutIDLabel] = "same-id"
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				// Should not modify update strategy when rollout ID hasn't changed
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				return obj
			},
		},
		{
			name: "native daemonSet rolloutID change, template change",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				oldObj.Annotations[appsv1beta1.RolloutIDLabel] = "old-id"
				newObj.Annotations[appsv1beta1.RolloutIDLabel] = "new-id"
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Annotations[appsv1beta1.RolloutIDLabel] = "new-id"
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Annotations[util.DaemonSetOriginalUpdateStrategy] = string(apps.RollingUpdateDaemonSetStrategyType)
				obj.Spec.UpdateStrategy.Type = apps.OnDeleteDaemonSetStrategyType
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				return obj
			},
		},
		{
			name: "native daemonSet image v1->v2, no matched rollout",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "other-name",
				}
				return obj
			},
		},
		{
			name: "native daemonSet image v1->v2, matched rollout with empty release",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				obj.Spec.Strategy = appsv1beta1.RolloutStrategy{}
				return obj
			},
		},
		{
			name: "native daemonSet with rollout disabled status",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				obj.Status.Phase = appsv1beta1.RolloutPhaseDisabled
				return obj
			},
		},
		{
			name: "native daemonSet with rollout deletion timestamp",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Annotations[util.DaemonSetOriginalUpdateStrategy] = string(apps.RollingUpdateDaemonSetStrategyType)
				obj.Spec.UpdateStrategy.Type = apps.OnDeleteDaemonSetStrategyType
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				// Create rollout with deletion timestamp set
				now := metav1.Now()
				obj.DeletionTimestamp = &now
				// Add finalizers to prevent immediate deletion in fake client
				obj.Finalizers = []string{"test-finalizer"}
				return obj
			},
		},
		{
			name: "native daemonSet with already OnDelete strategy",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				oldObj.Spec.UpdateStrategy.Type = apps.OnDeleteDaemonSetStrategyType
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Spec.UpdateStrategy.Type = apps.OnDeleteDaemonSetStrategyType
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Spec.UpdateStrategy.Type = apps.OnDeleteDaemonSetStrategyType
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Annotations[util.DaemonSetOriginalUpdateStrategy] = string(apps.OnDeleteDaemonSetStrategyType)
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				return obj
			},
		},
		{
			name: "native daemonSet with nil annotations",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				oldObj.Annotations = nil
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Annotations = nil
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations = map[string]string{
					util.InRolloutProgressingAnnotation:  `{"rolloutName":"rollout-demo"}`,
					util.DaemonSetOriginalUpdateStrategy: string(apps.RollingUpdateDaemonSetStrategyType),
				}
				obj.Spec.UpdateStrategy.Type = apps.OnDeleteDaemonSetStrategyType
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				return obj
			},
		},
		{
			name: "native daemonSet with multiple environment variables change",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Env = []v1.EnvVar{
					{Name: "ENV1", Value: "value1"},
					{Name: "ENV2", Value: "value2"},
				}
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Env = []v1.EnvVar{
					{Name: "ENV1", Value: "value1"},
					{Name: "ENV2", Value: "value2"},
				}
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Annotations[util.DaemonSetOriginalUpdateStrategy] = string(apps.RollingUpdateDaemonSetStrategyType)
				obj.Spec.UpdateStrategy.Type = apps.OnDeleteDaemonSetStrategyType
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				return obj
			},
		},
		{
			name: "native daemonSet with empty rolloutID becomes non-empty",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				// oldObj has no rolloutID (empty)
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Annotations[appsv1beta1.RolloutIDLabel] = "new-rollout-id"
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Annotations[appsv1beta1.RolloutIDLabel] = "new-rollout-id"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Annotations[util.DaemonSetOriginalUpdateStrategy] = string(apps.RollingUpdateDaemonSetStrategyType)
				obj.Spec.UpdateStrategy.Type = apps.OnDeleteDaemonSetStrategyType
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				return obj
			},
		},
		{
			name: "native daemonSet with traffic routing strategy",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Annotations[util.DaemonSetOriginalUpdateStrategy] = string(apps.RollingUpdateDaemonSetStrategyType)
				obj.Spec.UpdateStrategy.Type = apps.OnDeleteDaemonSetStrategyType
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				obj.Spec.Strategy.Canary = &appsv1beta1.CanaryStrategy{
					TrafficRoutings: []appsv1beta1.TrafficRoutingRef{
						{
							Service: "echoserver",
							Ingress: &appsv1beta1.IngressTrafficRouting{
								Name: "echoserver",
							},
						},
					},
				}
				return obj
			},
		},
	}

	decoder := admission.NewDecoder(scheme)
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			client := fake.NewClientBuilder().WithScheme(scheme).Build()
			h := WorkloadHandler{
				Client:  client,
				Decoder: decoder,
				Finder:  util.NewControllerFinder(client),
			}
			rollout := cs.getRollout()
			if err := client.Create(context.TODO(), rollout); err != nil {
				t.Errorf(err.Error())
			}

			oldObj, newObj := cs.getObjs()
			_, err := h.handleNativeDaemonSet(newObj, oldObj)
			if cs.isError && err == nil {
				t.Fatal("handleNativeDaemonSet failed")
			} else if !cs.isError && err != nil {
				t.Fatalf(err.Error())
			}
			if !reflect.DeepEqual(newObj, cs.expectObj()) {
				by, _ := json.Marshal(newObj)
				expectedBy, _ := json.Marshal(cs.expectObj())
				t.Fatalf("handleNativeDaemonSet failed\nExpected: %s\nActual: %s", string(expectedBy), string(by))
			}
		})
	}
}

func TestHandlerNativeDaemonSetErrorCases(t *testing.T) {
	cases := []struct {
		name       string
		getObjs    func() (*apps.DaemonSet, *apps.DaemonSet)
		getRollout func() *appsv1beta1.Rollout
		setupError func(*fake.ClientBuilder) *fake.ClientBuilder
		isError    bool
	}{
		{
			name: "native daemonSet with invalid rollout reference",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "invalid/version", // Invalid API version
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				return obj
			},
			isError: false, // Should not error, just no match
		},
		{
			name: "native daemonSet with mismatched kind",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "Deployment", // Wrong kind
					Name:       "echoserver",
				}
				return obj
			},
			isError: false, // Should not error, just no match
		},
		{
			name: "native daemonSet with mismatched name",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "different-name", // Wrong name
				}
				return obj
			},
			isError: false, // Should not error, just no match
		},
	}

	decoder := admission.NewDecoder(scheme)
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			clientBuilder := fake.NewClientBuilder().WithScheme(scheme)
			if cs.setupError != nil {
				clientBuilder = cs.setupError(clientBuilder)
			}
			client := clientBuilder.Build()

			h := WorkloadHandler{
				Client:  client,
				Decoder: decoder,
				Finder:  util.NewControllerFinder(client),
			}

			rollout := cs.getRollout()
			if err := client.Create(context.TODO(), rollout); err != nil {
				t.Errorf(err.Error())
			}

			oldObj, newObj := cs.getObjs()
			changed, err := h.handleNativeDaemonSet(newObj, oldObj)

			if cs.isError {
				if err == nil {
					t.Fatal("handleNativeDaemonSet should have failed")
				}
				return
			} else if !cs.isError && err != nil {
				t.Fatalf("handleNativeDaemonSet failed with error: %v", err)
			}

			// For error cases that don't match rollout, should return false (no changes)
			if !changed {
				// Verify that the daemonset wasn't modified
				_, expected := cs.getObjs()
				expected.Spec.Template.Spec.Containers[0].Image = "echoserver:v2" // Apply the image change but no rollout logic
				if !reflect.DeepEqual(newObj, expected) {
					t.Fatalf("handleNativeDaemonSet should not have modified the daemonset when no rollout matches")
				}
			}
		})
	}
}

func TestHandlerNativeDaemonSetTemplateComparison(t *testing.T) {
	cases := []struct {
		name        string
		getObjs     func() (*apps.DaemonSet, *apps.DaemonSet)
		expectObj   func() *apps.DaemonSet
		getRollout  func() *appsv1beta1.Rollout
		shouldEnter bool
	}{
		{
			name: "native daemonSet with only label change (no effective change)",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				oldObj.Spec.Template.Labels = map[string]string{
					"app":     "echoserver",
					"version": "v1",
				}
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Spec.Template.Labels = map[string]string{
					"app":     "echoserver",
					"version": "v1.1",
				}
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Spec.Template.Labels = map[string]string{
					"app":     "echoserver",
					"version": "v1.1",
				}
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Annotations[util.DaemonSetOriginalUpdateStrategy] = string(apps.RollingUpdateDaemonSetStrategyType)
				obj.Spec.UpdateStrategy.Type = apps.OnDeleteDaemonSetStrategyType
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				return obj
			},
			shouldEnter: true, // Should enter rollout because labels changed
		},
		{
			name: "native daemonSet with image change",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Image = "echoserver:v2"
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Annotations[util.DaemonSetOriginalUpdateStrategy] = string(apps.RollingUpdateDaemonSetStrategyType)
				obj.Spec.UpdateStrategy.Type = apps.OnDeleteDaemonSetStrategyType
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				return obj
			},
			shouldEnter: true, // Should enter rollout because image changed
		},
		{
			name: "native daemonSet with resource requirements change",
			getObjs: func() (*apps.DaemonSet, *apps.DaemonSet) {
				oldObj := nativeDaemonSetDemo.DeepCopy()
				newObj := nativeDaemonSetDemo.DeepCopy()
				newObj.Spec.Template.Spec.Containers[0].Resources = v1.ResourceRequirements{
					Limits: v1.ResourceList{
						v1.ResourceCPU:    resource.MustParse("500m"),
						v1.ResourceMemory: resource.MustParse("512Mi"),
					},
				}
				return oldObj, newObj
			},
			expectObj: func() *apps.DaemonSet {
				obj := nativeDaemonSetDemo.DeepCopy()
				obj.Spec.Template.Spec.Containers[0].Resources = v1.ResourceRequirements{
					Limits: v1.ResourceList{
						v1.ResourceCPU:    resource.MustParse("500m"),
						v1.ResourceMemory: resource.MustParse("512Mi"),
					},
				}
				obj.Annotations[util.InRolloutProgressingAnnotation] = `{"rolloutName":"rollout-demo"}`
				obj.Annotations[util.DaemonSetOriginalUpdateStrategy] = string(apps.RollingUpdateDaemonSetStrategyType)
				obj.Spec.UpdateStrategy.Type = apps.OnDeleteDaemonSetStrategyType
				return obj
			},
			getRollout: func() *appsv1beta1.Rollout {
				obj := rolloutDemo.DeepCopy()
				obj.Spec.WorkloadRef = appsv1beta1.ObjectRef{
					APIVersion: "apps/v1",
					Kind:       "DaemonSet",
					Name:       "echoserver",
				}
				return obj
			},
			shouldEnter: true, // Should enter rollout because resources changed
		},
	}

	decoder := admission.NewDecoder(scheme)
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			client := fake.NewClientBuilder().WithScheme(scheme).Build()
			h := WorkloadHandler{
				Client:  client,
				Decoder: decoder,
				Finder:  util.NewControllerFinder(client),
			}
			rollout := cs.getRollout()
			if err := client.Create(context.TODO(), rollout); err != nil {
				t.Errorf(err.Error())
			}

			oldObj, newObj := cs.getObjs()
			changed, err := h.handleNativeDaemonSet(newObj, oldObj)
			if err != nil {
				t.Fatalf("handleNativeDaemonSet failed with error: %v", err)
			}

			if changed != cs.shouldEnter {
				t.Fatalf("handleNativeDaemonSet returned changed=%v, expected=%v", changed, cs.shouldEnter)
			}

			if !reflect.DeepEqual(newObj, cs.expectObj()) {
				by, _ := json.Marshal(newObj)
				expectedBy, _ := json.Marshal(cs.expectObj())
				t.Fatalf("handleNativeDaemonSet template comparison failed\nExpected: %s\nActual: %s", string(expectedBy), string(by))
			}
		})
	}
}

func TestCheckWorkloadRule(t *testing.T) {
	ctx := context.Background()

	deploy1 := apps.Deployment{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "apps/v1",
			Kind:       "Deployments",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      "deploy1",
			Namespace: "default",
			Labels: map[string]string{
				"rollout.kruise.io": "true",
			},
		},
	}

	d1, err := json.Marshal(deploy1)
	assert.NoError(t, err)

	deploy2 := apps.Deployment{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "apps/v1",
			Kind:       "Deployments",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      "deploy2",
			Namespace: "default",
			Labels: map[string]string{
				"rollout.kruise.io": "false",
			},
		},
	}

	d2, err := json.Marshal(deploy2)
	assert.NoError(t, err)

	decoder := admission.NewDecoder(scheme)
	client := fake.NewClientBuilder().WithScheme(scheme).Build()
	h := WorkloadHandler{
		Client:  client,
		Decoder: decoder,
		Finder:  util.NewControllerFinder(client),
	}
	webhook := v12.MutatingWebhookConfiguration{
		ObjectMeta: metav1.ObjectMeta{
			Name: configuration.MutatingWebhookConfigurationName,
		},
		Webhooks: []v12.MutatingWebhook{
			{
				Rules: []v12.RuleWithOperations{
					{
						Rule: v12.Rule{
							APIGroups:   []string{"apps"},
							APIVersions: []string{"v1"},
							Resources:   []string{"deployments"},
						},
						Operations: []v12.OperationType{v12.Update},
					},
				},
				ObjectSelector: &metav1.LabelSelector{
					MatchLabels: map[string]string{
						"rollout.kruise.io": "true",
					},
				},
			},
		},
	}
	if err := client.Create(context.TODO(), &webhook); err != nil {
		t.Errorf(err.Error())
	}
	resource := metav1.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
	testCases := []struct {
		req admission.Request
		res bool
	}{
		{
			req: admission.Request{
				AdmissionRequest: addmissionv1.AdmissionRequest{
					Name:      deploy1.Name,
					Namespace: deploy1.Namespace,
					Resource:  resource,
					Object:    runtime.RawExtension{Raw: d1},
					DryRun:    pointer.Bool(false),
					Operation: addmissionv1.Update,
				},
			},
			res: true,
		},
		{
			req: admission.Request{
				AdmissionRequest: addmissionv1.AdmissionRequest{
					Name:      deploy2.Name,
					Namespace: deploy2.Namespace,
					Resource:  resource,
					Object:    runtime.RawExtension{Raw: d2},
					DryRun:    pointer.Bool(false),
					Operation: addmissionv1.Update,
				},
			},
			res: false,
		},
	}

	for _, s := range testCases {
		r, err := h.checkWorkloadRules(ctx, s.req)
		assert.NoError(t, err)
		assert.Equal(t, s.res, r)
	}
}
