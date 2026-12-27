package resources

import (
	"fmt"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	platformv1alpha1 "github.com/SimBienvenueHoulBoumi/devzone-org-operator/api/v1alpha1"
)

func testOrg() *platformv1alpha1.Organization {
	return &platformv1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Name: "4037"},
		Spec:       platformv1alpha1.OrganizationSpec{ZitadelID: "4037", DisplayName: "Acme", Slug: "acme"},
	}
}

func TestNamespaceNomEtiquettes(t *testing.T) {
	ns := Namespace(testOrg())
	if ns.Name != "org-acme" {
		t.Fatalf("nom = %q, attendu org-acme", ns.Name)
	}
	for k, v := range map[string]string{OrgLabel: "acme", ZitadelIDLabel: "4037", ManagedByLabel: ManagedByValue, "pod-security.kubernetes.io/enforce": "baseline"} {
		if ns.Labels[k] != v {
			t.Errorf("étiquette %s = %q, attendu %q", k, ns.Labels[k], v)
		}
	}
}

func TestResolveQuotaValeursParDefautEtSurcharge(t *testing.T) {
	def := Quota{CPU: resource.MustParse("2"), Memory: resource.MustParse("4Gi"), Pods: 20}
	org := testOrg()
	if q := ResolveQuota(org, def); q.CPU.Cmp(def.CPU) != 0 || q.Pods != 20 {
		t.Fatalf("sans surcharge, attendu les valeurs par défaut, obtenu %+v", q)
	}
	cpu, pods := resource.MustParse("500m"), int64(5)
	org.Spec.Quota = platformv1alpha1.QuotaSpec{CPU: &cpu, Pods: &pods}
	q := ResolveQuota(org, def)
	if q.CPU.Cmp(cpu) != 0 || q.Pods != 5 || q.Memory.Cmp(def.Memory) != 0 {
		t.Fatalf("surcharge partielle incorrecte : %+v", q)
	}
}

func TestNetworkPolicyAccepteSeulementLeNamespaceEtTraefik(t *testing.T) {
	np := NetworkPolicy(testOrg(), []string{"traefik"})
	if np.Namespace != "org-acme" || len(np.Spec.Ingress) != 1 {
		t.Fatalf("politique inattendue : %+v", np.Spec)
	}
	from := np.Spec.Ingress[0].From
	if len(from) != 2 || from[0].PodSelector == nil || from[1].NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] != "traefik" {
		t.Fatalf("sources inattendues : %+v", from)
	}
	if len(np.Spec.PolicyTypes) != 1 || np.Spec.PolicyTypes[0] != "Ingress" {
		t.Fatalf("seule l'entrée doit être filtrée : %v", np.Spec.PolicyTypes)
	}
}

func TestAppProjectLimiteAuNamespaceEtAuxGroupesDeLOrganisation(t *testing.T) {
	p := AppProject(testOrg(), "argocd")
	if p.GetName() != "org-acme" || p.GetNamespace() != "argocd" {
		t.Fatalf("nom ou namespace inattendu : %s/%s", p.GetNamespace(), p.GetName())
	}
	dests, _, _ := unstructured.NestedSlice(p.Object, "spec", "destinations")
	if len(dests) != 1 || dests[0].(map[string]interface{})["namespace"] != "org-acme" {
		t.Fatalf("destinations inattendues : %v", dests)
	}
	whitelist, _, _ := unstructured.NestedSlice(p.Object, "spec", "clusterResourceWhitelist")
	if len(whitelist) != 0 {
		t.Fatalf("aucune ressource de niveau cluster ne doit être permise : %v", whitelist)
	}
	roles, _, _ := unstructured.NestedSlice(p.Object, "spec", "roles")
	admin := roles[1].(map[string]interface{})
	if g := admin["groups"].([]interface{}); len(g) != 1 || g[0] != "4037:argocd-admin" {
		t.Fatalf("groupes admin inattendus : %v", g)
	}
}

// Pourquoi : la lecture reste ouverte à l'ancienne clé du rôle tant que les accès ne sont pas tous migrés.
func TestAppProjectReadRoleAcceptsTheLegacyKey(t *testing.T) {
	roles, _, _ := unstructured.NestedSlice(AppProject(testOrg(), "argocd").Object, "spec", "roles")
	read := roles[0].(map[string]interface{})
	if read["name"] != "read" {
		t.Fatalf("read role name = %v", read["name"])
	}
	want := []interface{}{"4037:argocd-read", "4037:argocd-lecture", "4037:argocd-admin"}
	if g := read["groups"].([]interface{}); fmt.Sprint(g) != fmt.Sprint(want) {
		t.Fatalf("read groups = %v, want %v", g, want)
	}
	if p := read["policies"].([]interface{}); len(p) != 1 || p[0] != "p, proj:org-acme:read, applications, get, org-acme/*, allow" {
		t.Fatalf("read policies = %v", p)
	}
}

// Pourquoi : le quota borne aussi les limites mémoire (au double de la réserve), et les conteneurs muets
// reçoivent des valeurs par défaut au lieu d'être refusés par ce quota.
func TestQuotaBoundsMemoryLimitsAndDefaultsFillContainers(t *testing.T) {
	org := &platformv1alpha1.Organization{Spec: platformv1alpha1.OrganizationSpec{Slug: "acme", ZitadelID: "1"}}
	q := ResourceQuota(org, Quota{CPU: resource.MustParse("2"), Memory: resource.MustParse("4Gi"), Pods: 20})
	if got := q.Spec.Hard[corev1.ResourceLimitsMemory]; got.Cmp(resource.MustParse("8Gi")) != 0 {
		t.Fatalf("limits.memory = %s, want 8Gi", got.String())
	}
	lr := LimitRange(org)
	if lr.Namespace != "org-acme" || len(lr.Spec.Limits) != 1 {
		t.Fatalf("unexpected LimitRange: %+v", lr)
	}
	item := lr.Spec.Limits[0]
	if _, ok := item.Default[corev1.ResourceCPU]; ok {
		t.Fatal("no default CPU limit expected")
	}
	if item.Default.Memory().Cmp(resource.MustParse("512Mi")) != 0 || item.DefaultRequest.Memory().Cmp(resource.MustParse("64Mi")) != 0 {
		t.Fatalf("unexpected defaults: %+v", item)
	}
}
