// Package sync aligne les Organization du cluster sur les organisations de Zitadel.
package sync

import (
	"context"
	"fmt"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	platformv1alpha1 "github.com/SimBienvenueHoulBoumi/devzone-org-operator/api/v1alpha1"
	"github.com/SimBienvenueHoulBoumi/devzone-org-operator/internal/zitadel"
)

const (
	// SourceLabel marque les Organization créées par la synchronisation : elle ne touche qu'à celles-là.
	SourceLabel = "platform.devzone.io/source"
	// SourceZitadel est la valeur de SourceLabel.
	SourceZitadel = "zitadel"
)

// Syncer compare périodiquement Zitadel et les Organization, puis corrige l'écart.
//
// Pourquoi une réconciliation périodique plutôt que des événements : aucun événement ne peut
// être perdu, et après une panne l'écart est rattrapé au passage suivant.
type Syncer struct {
	Client     client.Client
	Zitadel    zitadel.Client
	Interval   time.Duration
	ExcludeIDs map[string]bool
}

// Start lance la boucle jusqu'à l'arrêt du contexte (interface manager.Runnable).
func (s *Syncer) Start(ctx context.Context) error {
	log := logf.FromContext(ctx).WithName("sync")
	ticker := time.NewTicker(s.Interval)
	defer ticker.Stop()
	for {
		if err := s.SyncOnce(ctx); err != nil {
			log.Error(err, "synchronisation Zitadel échouée, nouvel essai au prochain passage")
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// NeedLeaderElection : une seule instance synchronise à la fois.
func (s *Syncer) NeedLeaderElection() bool { return true }

// SyncOnce effectue un passage complet.
func (s *Syncer) SyncOnce(ctx context.Context) error {
	log := logf.FromContext(ctx).WithName("sync")

	orgs, err := s.Zitadel.ListOrganizations(ctx)
	if err != nil {
		return fmt.Errorf("lecture des organisations Zitadel : %w", err)
	}
	wanted := map[string]zitadel.Organization{}
	for _, o := range orgs {
		if o.Active && !s.ExcludeIDs[o.ID] {
			wanted[o.ID] = o
		}
	}

	var all platformv1alpha1.OrganizationList
	if err := s.Client.List(ctx, &all); err != nil {
		return fmt.Errorf("liste des Organization : %w", err)
	}
	used := map[string]bool{}
	managed := map[string]*platformv1alpha1.Organization{}
	for i := range all.Items {
		o := &all.Items[i]
		used[o.Spec.Slug] = true
		if o.Labels[SourceLabel] == SourceZitadel {
			managed[o.Spec.ZitadelID] = o
		}
	}

	for id, z := range wanted {
		if existing, ok := managed[id]; ok {
			if existing.Spec.DisplayName != z.Name {
				existing.Spec.DisplayName = z.Name
				if err := s.Client.Update(ctx, existing); err != nil {
					return fmt.Errorf("renommage de %s : %w", id, err)
				}
				log.Info("organisation renommée", "zitadelID", id, "nom", z.Name)
			}
			continue
		}
		slug := UniqueSlug(Slugify(z.Name), id, used)
		used[slug] = true
		org := &platformv1alpha1.Organization{
			ObjectMeta: metav1.ObjectMeta{Name: id, Labels: map[string]string{SourceLabel: SourceZitadel}},
			Spec:       platformv1alpha1.OrganizationSpec{ZitadelID: id, DisplayName: z.Name, Slug: slug},
		}
		if err := s.Client.Create(ctx, org); err != nil {
			return fmt.Errorf("création de %s : %w", id, err)
		}
		log.Info("organisation créée", "zitadelID", id, "slug", slug)
	}

	// Garde-fou : une liste vide alors que des organisations existent ressemble davantage à
	// une panne qu'à une suppression de toutes les organisations. Rien n'est supprimé.
	if len(wanted) == 0 && len(managed) > 0 {
		log.Info("Zitadel ne renvoie aucune organisation active : suppressions suspendues par prudence")
		return nil
	}
	for id, existing := range managed {
		if _, ok := wanted[id]; ok {
			continue
		}
		if err := s.Client.Delete(ctx, existing); client.IgnoreNotFound(err) != nil {
			return fmt.Errorf("suppression de %s : %w", id, err)
		}
		log.Info("organisation supprimée (absente ou inactive dans Zitadel)", "zitadelID", id)
	}
	return nil
}
