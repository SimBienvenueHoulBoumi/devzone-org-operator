// Package resources construit les objets Kubernetes d'une organisation.
//
// Pourquoi des fonctions pures : la forme voulue de chaque objet se teste sans cluster,
// et le contrôleur se limite à comparer et appliquer.
package resources

import (
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	platformv1alpha1 "github.com/SimBienvenueHoulBoumi/devzone-org-operator/api/v1alpha1"
)

const (
	// ManagedByLabel marque tout objet créé par l'opérateur.
	ManagedByLabel = "app.kubernetes.io/managed-by"
	// ManagedByValue est la valeur de ManagedByLabel.
	ManagedByValue = "devzone-org-operator"
	// OrgLabel porte le slug de l'organisation propriétaire.
	OrgLabel = "platform.devzone.io/org"
	// ZitadelIDLabel porte l'identifiant Zitadel de l'organisation.
	ZitadelIDLabel = "platform.devzone.io/zitadel-id"

	// RoleArgoCDRead est le rôle Zitadel qui donne la lecture dans Argo CD.
	RoleArgoCDRead = "argocd-read"
	// LegacyRoleArgoCDRead est l'ancienne clé de RoleArgoCDRead, encore acceptée le temps que tous les accès
	// soient migrés (infra-ansible #348).
	LegacyRoleArgoCDRead = "argocd-lecture"
	// RoleArgoCDAdmin est le rôle Zitadel qui donne l'administration dans Argo CD.
	RoleArgoCDAdmin = "argocd-admin"
)

// AppProjectGVK identifie la ressource AppProject d'Argo CD (manipulée sans dépendre du module Argo CD).
var AppProjectGVK = schema.GroupVersionKind{Group: "argoproj.io", Version: "v1alpha1", Kind: "AppProject"}

// Config regroupe les réglages communs à toutes les organisations.
type Config struct {
	// ArgoCDNamespace est le namespace où vivent les AppProject.
	ArgoCDNamespace string
	// IngressNamespaces sont les namespaces autorisés à joindre ceux des organisations (Traefik).
	IngressNamespaces []string
	// DefaultQuota s'applique quand l'organisation ne précise pas son quota.
	DefaultQuota Quota
}

// Quota est un quota résolu (toutes les valeurs présentes).
type Quota struct {
	CPU    resource.Quantity
	Memory resource.Quantity
	Pods   int64
}

// NamespaceName renvoie le namespace d'une organisation.
func NamespaceName(org *platformv1alpha1.Organization) string {
	return "org-" + org.Spec.Slug
}

// Labels renvoie les étiquettes communes aux objets d'une organisation.
func Labels(org *platformv1alpha1.Organization) map[string]string {
	return map[string]string{
		ManagedByLabel: ManagedByValue,
		OrgLabel:       org.Spec.Slug,
		ZitadelIDLabel: org.Spec.ZitadelID,
	}
}

// Group renvoie le nom du groupe OIDC d'un rôle pour une organisation : <zitadelID>:<rôle>.
// Le préfixe par organisation empêche un rôle d'une organisation de valoir dans une autre.
func Group(org *platformv1alpha1.Organization, role string) string {
	return org.Spec.ZitadelID + ":" + role
}

// Namespace construit le namespace de l'organisation, avec la sécurité des pods « baseline ».
func Namespace(org *platformv1alpha1.Organization) *corev1.Namespace {
	labels := Labels(org)
	labels["pod-security.kubernetes.io/enforce"] = "baseline"
	labels["pod-security.kubernetes.io/warn"] = "restricted"
	return &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: NamespaceName(org), Labels: labels},
	}
}

// ResolveQuota complète le quota de l'organisation avec les valeurs par défaut.
func ResolveQuota(org *platformv1alpha1.Organization, def Quota) Quota {
	q := def
	if org.Spec.Quota.CPU != nil {
		q.CPU = *org.Spec.Quota.CPU
	}
	if org.Spec.Quota.Memory != nil {
		q.Memory = *org.Spec.Quota.Memory
	}
	if org.Spec.Quota.Pods != nil {
		q.Pods = *org.Spec.Quota.Pods
	}
	return q
}

// memoryLimitFactor borne la somme des limites mémoire par rapport à la mémoire réservée :
// une organisation peut déborder jusqu'au double de ce qu'elle réserve, jamais plus.
const memoryLimitFactor = 2

// ResourceQuota plafonne les ressources du namespace de l'organisation.
func ResourceQuota(org *platformv1alpha1.Organization, q Quota) *corev1.ResourceQuota {
	memLimit := *resource.NewQuantity(q.Memory.Value()*memoryLimitFactor, resource.BinarySI)
	return &corev1.ResourceQuota{
		ObjectMeta: metav1.ObjectMeta{Name: "org-quota", Namespace: NamespaceName(org), Labels: Labels(org)},
		Spec: corev1.ResourceQuotaSpec{
			Hard: corev1.ResourceList{
				corev1.ResourceRequestsCPU:    q.CPU,
				corev1.ResourceRequestsMemory: q.Memory,
				corev1.ResourceLimitsMemory:   memLimit,
				corev1.ResourcePods:           *resource.NewQuantity(q.Pods, resource.DecimalSI),
			},
		},
	}
}

// LimitRange donne des valeurs par défaut aux conteneurs qui ne déclarent rien : sans elles, le quota
// (requests et limites mémoire) refuserait leurs pods. Pas de limite CPU : le CPU reste partagé.
func LimitRange(org *platformv1alpha1.Organization) *corev1.LimitRange {
	return &corev1.LimitRange{
		ObjectMeta: metav1.ObjectMeta{Name: "org-defaults", Namespace: NamespaceName(org), Labels: Labels(org)},
		Spec: corev1.LimitRangeSpec{
			Limits: []corev1.LimitRangeItem{{
				Type: corev1.LimitTypeContainer,
				DefaultRequest: corev1.ResourceList{
					corev1.ResourceMemory: resource.MustParse("64Mi"),
					corev1.ResourceCPU:    resource.MustParse("50m"),
				},
				Default: corev1.ResourceList{
					corev1.ResourceMemory: resource.MustParse("512Mi"),
				},
			}},
		},
	}
}

// NetworkPolicy n'accepte en entrée que le trafic du namespace lui-même et des namespaces
// d'entrée (Traefik). Chaque organisation ayant la même règle, le trafic entre organisations
// est bloqué à la réception. La sortie reste libre (Internet, DNS).
func NetworkPolicy(org *platformv1alpha1.Organization, ingressNamespaces []string) *networkingv1.NetworkPolicy {
	peers := []networkingv1.NetworkPolicyPeer{{PodSelector: &metav1.LabelSelector{}}}
	for _, ns := range ingressNamespaces {
		peers = append(peers, networkingv1.NetworkPolicyPeer{
			NamespaceSelector: &metav1.LabelSelector{
				MatchLabels: map[string]string{"kubernetes.io/metadata.name": ns},
			},
		})
	}
	return &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: "org-isolation", Namespace: NamespaceName(org), Labels: Labels(org)},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
			Ingress:     []networkingv1.NetworkPolicyIngressRule{{From: peers}},
		},
	}
}

// AppProject limite les déploiements Argo CD de l'organisation à son namespace, sans aucune
// ressource de niveau cluster, et relie les rôles Argo CD aux groupes OIDC de l'organisation.
func AppProject(org *platformv1alpha1.Organization, argocdNamespace string) *unstructured.Unstructured {
	ns := NamespaceName(org)
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(AppProjectGVK)
	u.SetName(ns)
	u.SetNamespace(argocdNamespace)
	u.SetLabels(Labels(org))
	u.Object["spec"] = map[string]interface{}{
		"description": "Organization " + org.Spec.DisplayName,
		"sourceRepos": []interface{}{"*"},
		"destinations": []interface{}{
			map[string]interface{}{"server": "https://kubernetes.default.svc", "namespace": ns},
		},
		"clusterResourceWhitelist": []interface{}{},
		"roles": []interface{}{
			map[string]interface{}{
				"name":        "read",
				"description": "Read the organization's applications",
				"groups": []interface{}{
					Group(org, RoleArgoCDRead), Group(org, LegacyRoleArgoCDRead), Group(org, RoleArgoCDAdmin),
				},
				"policies": []interface{}{
					"p, proj:" + ns + ":read, applications, get, " + ns + "/*, allow",
				},
			},
			map[string]interface{}{
				"name":        "admin",
				"description": "Administer the organization's applications",
				"groups":      []interface{}{Group(org, RoleArgoCDAdmin)},
				"policies": []interface{}{
					"p, proj:" + ns + ":admin, applications, *, " + ns + "/*, allow",
				},
			},
		},
	}
	return u
}
