// Package v1alpha1 définit la ressource Organization du groupe platform.devzone.io.
//
// Pourquoi une ressource dédiée : elle rend l'état de chaque organisation visible et
// auditable dans le cluster (kubectl get organizations), et découple la source (Zitadel)
// de la création des objets Kubernetes.
// +kubebuilder:object:generate=true
// +groupName=platform.devzone.io
package v1alpha1

import (
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/scheme"
)

var (
	// GroupVersion identifie l'API de l'opérateur.
	GroupVersion = schema.GroupVersion{Group: "platform.devzone.io", Version: "v1alpha1"}

	// SchemeBuilder enregistre les types de ce paquet dans un scheme.
	SchemeBuilder = &scheme.Builder{GroupVersion: GroupVersion}

	// AddToScheme ajoute les types de ce paquet au scheme donné.
	AddToScheme = SchemeBuilder.AddToScheme
)
