package sync

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	platformv1alpha1 "github.com/SimBienvenueHoulBoumi/devzone-org-operator/api/v1alpha1"
	"github.com/SimBienvenueHoulBoumi/devzone-org-operator/internal/zitadel"
)

type fakeZitadel struct{ orgs []zitadel.Organization }

func (f *fakeZitadel) ListOrganizations(context.Context) ([]zitadel.Organization, error) {
	return f.orgs, nil
}

func newSyncer(t *testing.T, z *fakeZitadel, existing ...client.Object) (*Syncer, client.Client) {
	t.Helper()
	scheme := runtime.NewScheme()
	_ = platformv1alpha1.AddToScheme(scheme)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(existing...).Build()
	return &Syncer{Client: c, Zitadel: z, ExcludeIDs: map[string]bool{"1": true}}, c
}

func list(t *testing.T, c client.Client) map[string]platformv1alpha1.Organization {
	t.Helper()
	var l platformv1alpha1.OrganizationList
	if err := c.List(context.Background(), &l); err != nil {
		t.Fatal(err)
	}
	out := map[string]platformv1alpha1.Organization{}
	for _, o := range l.Items {
		out[o.Spec.ZitadelID] = o
	}
	return out
}

func managedOrg(id, name, slug string) *platformv1alpha1.Organization {
	return &platformv1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Name: id, Labels: map[string]string{SourceLabel: SourceZitadel}},
		Spec:       platformv1alpha1.OrganizationSpec{ZitadelID: id, DisplayName: name, Slug: slug},
	}
}

func TestSyncCreeLesOrganisationsActivesHorsExclusions(t *testing.T) {
	z := &fakeZitadel{orgs: []zitadel.Organization{
		{ID: "1", Name: "devzone", Active: true}, // exclue (organisation de la plateforme)
		{ID: "10", Name: "Société Acme", Active: true},
		{ID: "20", Name: "Inactive", Active: false},
	}}
	s, c := newSyncer(t, z)
	if err := s.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := list(t, c)
	if len(got) != 1 || got["10"].Spec.Slug != "societe-acme" || got["10"].Labels[SourceLabel] != SourceZitadel {
		t.Fatalf("attendu seulement l'organisation 10 (slug societe-acme), obtenu %+v", got)
	}
}

func TestSyncRenommeSansChangerLeSlug(t *testing.T) {
	z := &fakeZitadel{orgs: []zitadel.Organization{{ID: "10", Name: "Acme Monde", Active: true}}}
	s, c := newSyncer(t, z, managedOrg("10", "Acme", "acme"))
	if err := s.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	o := list(t, c)["10"]
	if o.Spec.DisplayName != "Acme Monde" || o.Spec.Slug != "acme" {
		t.Fatalf("renommage incorrect : %+v", o.Spec)
	}
}

func TestSyncSupprimeLesOrganisationsDisparues(t *testing.T) {
	z := &fakeZitadel{orgs: []zitadel.Organization{{ID: "10", Name: "Acme", Active: true}}}
	s, c := newSyncer(t, z, managedOrg("10", "Acme", "acme"), managedOrg("30", "Ancienne", "ancienne"))
	if err := s.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := list(t, c); len(got) != 1 || got["30"].Name != "" {
		t.Fatalf("l'organisation 30 aurait dû être supprimée : %+v", got)
	}
}

func TestSyncNeSupprimeRienSiZitadelRenvoieUneListeVide(t *testing.T) {
	s, c := newSyncer(t, &fakeZitadel{}, managedOrg("10", "Acme", "acme"))
	if err := s.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(list(t, c)) != 1 {
		t.Fatal("une liste vide ne doit rien supprimer")
	}
}

func TestSyncNeToucheQuAuxOrganisationsQuIlGere(t *testing.T) {
	manual := &platformv1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Name: "manuelle"},
		Spec:       platformv1alpha1.OrganizationSpec{ZitadelID: "99", DisplayName: "Manuelle", Slug: "acme"},
	}
	z := &fakeZitadel{orgs: []zitadel.Organization{{ID: "10", Name: "Acme", Active: true}}}
	s, c := newSyncer(t, z, manual)
	if err := s.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := list(t, c)
	if _, ok := got["99"]; !ok {
		t.Fatal("une Organization créée à la main ne doit pas être supprimée")
	}
	if got["10"].Spec.Slug != "acme-10" {
		t.Fatalf("collision de slug mal gérée : %q", got["10"].Spec.Slug)
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Société Générale": "societe-generale",
		"  ACME -- Corp  ": "acme-corp",
		"日本":               "org",
		"a__b":             "a-b",
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, attendu %q", in, got, want)
		}
	}
}
