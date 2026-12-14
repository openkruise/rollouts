/*
Copyright 2023 The Kruise Authors.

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

package v1alpha1

import (
	"testing"

	"github.com/stretchr/testify/require"
	utilpointer "k8s.io/utils/pointer"

	"github.com/openkruise/rollouts/api/v1beta1"
)

func TestRolloutCanaryStatusReplicasConversion(t *testing.T) {
	cases := []struct {
		name     string
		replicas *int32
	}{
		{name: "unset"},
		{name: "zero", replicas: utilpointer.Int32(0)},
		{name: "positive", replicas: utilpointer.Int32(12)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			original := &v1beta1.Rollout{
				Spec: v1beta1.RolloutSpec{Strategy: v1beta1.RolloutStrategy{Canary: &v1beta1.CanaryStrategy{}}},
				Status: v1beta1.RolloutStatus{
					CanaryStatus: &v1beta1.CanaryStatus{Replicas: tc.replicas},
				},
			}
			alpha := &Rollout{}
			require.NoError(t, alpha.ConvertFrom(original))
			require.NotNil(t, alpha.Status.CanaryStatus)
			require.Equal(t, tc.replicas, alpha.Status.CanaryStatus.Replicas)

			roundTrip := &v1beta1.Rollout{}
			require.NoError(t, alpha.ConvertTo(roundTrip))
			require.NotNil(t, roundTrip.Status.CanaryStatus)
			require.Equal(t, tc.replicas, roundTrip.Status.CanaryStatus.Replicas)
		})
	}
}
