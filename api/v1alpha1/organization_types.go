package v1alpha1

import (
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// QuotaSpec plafonne les ressources d'une organisation dans son namespace.
type QuotaSpec struct {
	// CPU demandé au total (requests.cpu).
	// +optional
	CPU *resource.Quantity `json:"cpu,omitempty"`
	// Memory demandée au total (requests.memory).
	// +optional
	Memory *resource.Quantity `json:"memory,omitempty"`
	// Pods est le nombre maximal de pods.
	// +optional
	// +kubebuilder:validation:Minimum=1
	Pods *int64 `json:"pods,omitempty"`
}

// OrganizationSpec décrit une organisation telle que vue par le cluster.
type OrganizationSpec struct {
	// ZitadelID est l'identifiant de l'organisation dans Zitadel. Immuable : c'est la
	// clé qui relie le cluster à la source d'identité.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="zitadelID est immuable"
	ZitadelID string `json:"zitadelID"`

	// DisplayName est le nom lisible, recopié depuis Zitadel.
	DisplayName string `json:"displayName"`

	// Slug sert à nommer le namespace (org-<slug>). Immuable : renommer l'organisation
	// dans Zitadel ne doit pas déplacer ses ressources.
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]{0,48}[a-z0-9])?$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="slug est immuable"
	Slug string `json:"slug"`

	// Quota appliqué au namespace de l'organisation.
	// +optional
	Quota QuotaSpec `json:"quota,omitempty"`
}

// OrganizationStatus reflète ce que le contrôleur a réellement mis en place.
type OrganizationStatus struct {
	// Namespace créé pour l'organisation.
	// +optional
	Namespace string `json:"namespace,omitempty"`
	// ObservedGeneration est la génération de spec déjà appliquée.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions standard (Ready).
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// Organization est l'espace d'une organisation Zitadel dans le cluster.
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,shortName=org
// +kubebuilder:printcolumn:name="Nom",type=string,JSONPath=`.spec.displayName`
// +kubebuilder:printcolumn:name="Namespace",type=string,JSONPath=`.status.namespace`
// +kubebuilder:printcolumn:name="Prête",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
type Organization struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   OrganizationSpec   `json:"spec,omitempty"`
	Status OrganizationStatus `json:"status,omitempty"`
}

// OrganizationList contient une liste d'Organization.
// +kubebuilder:object:root=true
type OrganizationList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Organization `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Organization{}, &OrganizationList{})
}
