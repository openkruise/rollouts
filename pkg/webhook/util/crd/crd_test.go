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

package crd

import (
	"context"
	"testing"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apiextensions-apiserver/pkg/client/clientset/clientset/fake"
	apiextensionslisters "k8s.io/apiextensions-apiserver/pkg/client/listers/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/cache"
)

func TestEnsureConversionServicePort(t *testing.T) {
	t.Setenv("WEBHOOK_HOST", "")
	t.Setenv("POD_NAMESPACE", "rollouts")
	t.Setenv("SERVICE_NAME", "webhook")
	customPort := int32(9443)
	for _, tt := range []struct {
		name      string
		service   string
		namespace string
		port      *int32
		want      int32
	}{
		{"custom port", "webhook", "rollouts", &customPort, 9443},
		{"unspecified port", "webhook", "rollouts", nil, 443},
		{"different service", "old", "rollouts", &customPort, 443},
		{"different namespace", "webhook", "old", &customPort, 443},
	} {
		t.Run(tt.name, func(t *testing.T) {
			crd := &apiextensionsv1.CustomResourceDefinition{
				ObjectMeta: metav1.ObjectMeta{Name: "rollouts.rollouts.kruise.io"},
				Spec: apiextensionsv1.CustomResourceDefinitionSpec{
					Group:    "rollouts.kruise.io",
					Names:    apiextensionsv1.CustomResourceDefinitionNames{Kind: "Rollout", Plural: "rollouts"},
					Versions: []apiextensionsv1.CustomResourceDefinitionVersion{{Name: "v1beta1", Served: true, Storage: true}},
					Conversion: &apiextensionsv1.CustomResourceConversion{
						Strategy: apiextensionsv1.WebhookConverter,
						Webhook: &apiextensionsv1.WebhookConversion{
							ClientConfig: &apiextensionsv1.WebhookClientConfig{
								Service:  &apiextensionsv1.ServiceReference{Name: tt.service, Namespace: tt.namespace, Port: tt.port},
								CABundle: []byte("old-ca"),
							},
						},
					},
				},
			}
			index := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
			if err := index.Add(crd); err != nil {
				t.Fatal(err)
			}
			client := fake.NewSimpleClientset(crd.DeepCopy())
			lister := apiextensionslisters.NewCustomResourceDefinitionLister(index)
			ca := []byte("new-ca")
			if err := Ensure(client, lister, ca); err != nil {
				t.Fatal(err)
			}
			updated, err := client.ApiextensionsV1().CustomResourceDefinitions().Get(context.Background(), crd.Name, metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			cfg := updated.Spec.Conversion.Webhook.ClientConfig
			if string(cfg.CABundle) != string(ca) {
				t.Errorf("CA bundle = %q, want %q", cfg.CABundle, ca)
			}
			svc := cfg.Service
			if svc == nil || svc.Name != "webhook" || svc.Namespace != "rollouts" || svc.Port == nil {
				t.Fatalf("unexpected service reference: %+v", svc)
			}
			if *svc.Port != tt.want {
				t.Errorf("service port = %d, want %d", *svc.Port, tt.want)
			}

			// Once the informer catches up, another sync should not write the CRD.
			if err := index.Update(updated); err != nil {
				t.Fatal(err)
			}
			client.ClearActions()
			if err := Ensure(client, lister, ca); err != nil {
				t.Fatal(err)
			}
			if len(client.Actions()) != 0 {
				t.Errorf("unexpected client actions on second sync: %v", client.Actions())
			}
		})
	}
}
