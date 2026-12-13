package resources

import (
	"testing"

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
