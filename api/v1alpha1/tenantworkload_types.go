/*
Copyright 2026.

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
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

type TenantWorkloadSpec struct {
	// +kubebuilder:validation:MinLength=1
	Image string `json:"image"`
	// +kubebuilder:default=1
	// +kubebuilder:validation:Minimum=0
	// +optional
	Replicas  *int32            `json:"replicas,omitempty"`
	Resources WorkloadResources `json:"resources"`
}

type WorkloadResources struct {
	// +kubebuilder:validation:XValidation:rule="'cpu' in self && 'memory' in self",message="requests must include cpu and memory"
	Requests corev1.ResourceList `json:"requests"`
	// +optional
	Limits corev1.ResourceList `json:"limits,omitempty"`
}

type TenantWorkloadStatus struct {
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="Applied",type=string,JSONPath=".status.conditions[?(@.type=='Applied')].status"

// TenantWorkload is the Schema for the tenantworkloads API
type TenantWorkload struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of TenantWorkload
	// +required
	Spec TenantWorkloadSpec `json:"spec"`

	// status defines the observed state of TenantWorkload
	// +optional
	Status TenantWorkloadStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// TenantWorkloadList contains a list of TenantWorkload
type TenantWorkloadList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []TenantWorkload `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &TenantWorkload{}, &TenantWorkloadList{})
		return nil
	})
}
