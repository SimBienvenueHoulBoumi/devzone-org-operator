package controller

import (
	"fmt"
	"testing"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	platformv1alpha1 "github.com/SimBienvenueHoulBoumi/devzone-org-operator/api/v1alpha1"
	"github.com/SimBienvenueHoulBoumi/devzone-org-operator/internal/resources"
)

func TestOrganizationCreeSonEspaceComplet(t *testing.T) {
	org := &platformv1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Name: "111"},
		Spec:       platformv1alpha1.OrganizationSpec{ZitadelID: "111", DisplayName: "Acme", Slug: "acme"},
	}
	if err := k8sClient.Create(testCtx, org); err != nil {
		t.Fatal(err)
	}

	ownedBy := func(o metav1.Object) error {
		for _, ref := range o.GetOwnerReferences() {
			if ref.Kind == "Organization" && ref.Name == "111" && ref.Controller != nil && *ref.Controller {
				return nil
			}
		}
		return fmt.Errorf("%s n'appartient pas à l'organisation", o.GetName())
	}

	eventually(t, func() error {
		var ns corev1.Namespace
		if err := k8sClient.Get(testCtx, client.ObjectKey{Name: "org-acme"}, &ns); err != nil {
			return err
		}
		if ns.Labels[resources.OrgLabel] != "acme" {
			return fmt.Errorf("étiquette org absente")
		}
		return ownedBy(&ns)
	})
	eventually(t, func() error {
		var q corev1.ResourceQuota
		if err := k8sClient.Get(testCtx, client.ObjectKey{Namespace: "org-acme", Name: "org-quota"}, &q); err != nil {
			return err
		}
		if q.Spec.Hard.Pods().Value() != 20 {
			return fmt.Errorf("quota de pods = %d", q.Spec.Hard.Pods().Value())
		}
		if lim, ok := q.Spec.Hard[corev1.ResourceLimitsMemory]; !ok || lim.Cmp(q.Spec.Hard[corev1.ResourceRequestsMemory]) <= 0 {
			return fmt.Errorf("limits.memory absent ou pas au-dessus des requests")
		}
		return ownedBy(&q)
	})
	eventually(t, func() error {
		var lr corev1.LimitRange
		if err := k8sClient.Get(testCtx, client.ObjectKey{Namespace: "org-acme", Name: "org-defaults"}, &lr); err != nil {
			return err
		}
		return ownedBy(&lr)
	})
	eventually(t, func() error {
		var np networkingv1.NetworkPolicy
		if err := k8sClient.Get(testCtx, client.ObjectKey{Namespace: "org-acme", Name: "org-isolation"}, &np); err != nil {
			return err
		}
		return ownedBy(&np)
	})
	eventually(t, func() error {
		p := &unstructured.Unstructured{}
		p.SetGroupVersionKind(resources.AppProjectGVK)
		if err := k8sClient.Get(testCtx, client.ObjectKey{Namespace: "argocd", Name: "org-acme"}, p); err != nil {
			return err
		}
		return ownedBy(p)
	})
	eventually(t, func() error {
		var got platformv1alpha1.Organization
		if err := k8sClient.Get(testCtx, client.ObjectKey{Name: "111"}, &got); err != nil {
			return err
		}
		if !meta.IsStatusConditionTrue(got.Status.Conditions, ConditionReady) || got.Status.Namespace != "org-acme" {
			return fmt.Errorf("statut pas encore prêt : %+v", got.Status)
		}
		return nil
	})
}

func TestQuotaCorrigeSiModifieAlaMain(t *testing.T) {
	org := &platformv1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Name: "222"},
		Spec:       platformv1alpha1.OrganizationSpec{ZitadelID: "222", DisplayName: "Globex", Slug: "globex"},
	}
	if err := k8sClient.Create(testCtx, org); err != nil {
		t.Fatal(err)
	}
	key := client.ObjectKey{Namespace: "org-globex", Name: "org-quota"}
	var q corev1.ResourceQuota
	eventually(t, func() error { return k8sClient.Get(testCtx, key, &q) })

	// Modification manuelle : le contrôleur doit remettre la valeur voulue (20 pods).
	q.Spec.Hard[corev1.ResourcePods] = resource.MustParse("999")
	if err := k8sClient.Update(testCtx, &q); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() error {
		var got corev1.ResourceQuota
		if err := k8sClient.Get(testCtx, key, &got); err != nil {
			return err
		}
		if n := got.Spec.Hard.Pods().Value(); n != 20 {
			return fmt.Errorf("quota de pods = %d, attendu 20 après correction", n)
		}
		return nil
	})
}
