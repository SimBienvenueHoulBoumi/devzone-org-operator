// Package controller réconcilie chaque Organization avec ses objets Kubernetes.
package controller

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	platformv1alpha1 "github.com/SimBienvenueHoulBoumi/devzone-org-operator/api/v1alpha1"
	"github.com/SimBienvenueHoulBoumi/devzone-org-operator/internal/resources"
)

// ConditionReady indique que tous les objets de l'organisation sont en place.
const ConditionReady = "Ready"

// OrganizationReconciler crée et maintient l'espace de chaque organisation.
//
// Les objets créés appartiennent à l'Organization (ownerReferences) : la supprimer
// supprime tout, par le ramasse-miettes de Kubernetes, sans finalizer à maintenir.
type OrganizationReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	Config resources.Config
}

// +kubebuilder:rbac:groups=platform.devzone.io,resources=organizations,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=platform.devzone.io,resources=organizations/status,verbs=get;update;patch
// +kubebuilder:rbac:groups="",resources=namespaces,verbs=get;list;watch;create;update;patch
// +kubebuilder:rbac:groups="",resources=resourcequotas,verbs=get;list;watch;create;update;patch
// +kubebuilder:rbac:groups="",resources=limitranges,verbs=get;list;watch;create;update;patch
// +kubebuilder:rbac:groups=networking.k8s.io,resources=networkpolicies,verbs=get;list;watch;create;update;patch
// +kubebuilder:rbac:groups=argoproj.io,resources=appprojects,verbs=get;list;watch;create;update;patch
// +kubebuilder:rbac:groups=coordination.k8s.io,resources=leases,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=events,verbs=create;patch

// Reconcile applique l'état voulu d'une Organization.
func (r *OrganizationReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	var org platformv1alpha1.Organization
	if err := r.Get(ctx, req.NamespacedName, &org); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !org.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil // le ramasse-miettes supprime les objets possédés
	}

	if err := r.apply(ctx, &org); err != nil {
		log.Error(err, "réconciliation incomplète", "organisation", org.Name)
		return ctrl.Result{}, r.setReady(ctx, &org, metav1.ConditionFalse, "EchecApplication", err.Error())
	}
	return ctrl.Result{}, r.setReady(ctx, &org, metav1.ConditionTrue, "Applique", "namespace, quota, valeurs par défaut, isolation réseau et projet Argo CD en place")
}

// apply crée ou corrige chaque objet de l'organisation.
func (r *OrganizationReconciler) apply(ctx context.Context, org *platformv1alpha1.Organization) error {
	wantNS := resources.Namespace(org)
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: wantNS.Name}}
	if err := r.upsert(ctx, org, ns, func() { mergeLabels(&ns.ObjectMeta, wantNS.Labels) }); err != nil {
		return fmt.Errorf("namespace : %w", err)
	}

	wantQuota := resources.ResourceQuota(org, resources.ResolveQuota(org, r.Config.DefaultQuota))
	quota := &corev1.ResourceQuota{ObjectMeta: metav1.ObjectMeta{Name: wantQuota.Name, Namespace: wantQuota.Namespace}}
	if err := r.upsert(ctx, org, quota, func() {
		mergeLabels(&quota.ObjectMeta, wantQuota.Labels)
		quota.Spec = wantQuota.Spec
	}); err != nil {
		return fmt.Errorf("quota : %w", err)
	}

	wantLR := resources.LimitRange(org)
	lr := &corev1.LimitRange{ObjectMeta: metav1.ObjectMeta{Name: wantLR.Name, Namespace: wantLR.Namespace}}
	if err := r.upsert(ctx, org, lr, func() {
		mergeLabels(&lr.ObjectMeta, wantLR.Labels)
		lr.Spec = wantLR.Spec
	}); err != nil {
		return fmt.Errorf("valeurs par défaut des conteneurs : %w", err)
	}

	wantNP := resources.NetworkPolicy(org, r.Config.IngressNamespaces)
	np := &networkingv1.NetworkPolicy{ObjectMeta: metav1.ObjectMeta{Name: wantNP.Name, Namespace: wantNP.Namespace}}
	if err := r.upsert(ctx, org, np, func() {
		mergeLabels(&np.ObjectMeta, wantNP.Labels)
		np.Spec = wantNP.Spec
	}); err != nil {
		return fmt.Errorf("isolation réseau : %w", err)
	}

	wantProj := resources.AppProject(org, r.Config.ArgoCDNamespace)
	proj := &unstructured.Unstructured{}
	proj.SetGroupVersionKind(resources.AppProjectGVK)
	proj.SetName(wantProj.GetName())
	proj.SetNamespace(wantProj.GetNamespace())
	if err := r.upsert(ctx, org, proj, func() {
		proj.SetLabels(wantProj.GetLabels())
		proj.Object["spec"] = wantProj.Object["spec"]
	}); err != nil {
		return fmt.Errorf("projet Argo CD : %w", err)
	}
	return nil
}

// upsert crée ou met à jour obj, puis le rattache à l'organisation.
func (r *OrganizationReconciler) upsert(ctx context.Context, org *platformv1alpha1.Organization, obj client.Object, mutate func()) error {
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, obj, func() error {
		mutate()
		return controllerutil.SetControllerReference(org, obj, r.Scheme)
	})
	return err
}

// setReady met à jour la condition Ready et le namespace dans le statut.
func (r *OrganizationReconciler) setReady(ctx context.Context, org *platformv1alpha1.Organization, status metav1.ConditionStatus, reason, msg string) error {
	org.Status.Namespace = resources.NamespaceName(org)
	org.Status.ObservedGeneration = org.Generation
	meta.SetStatusCondition(&org.Status.Conditions, metav1.Condition{
		Type: ConditionReady, Status: status, Reason: reason, Message: msg, ObservedGeneration: org.Generation,
	})
	if err := r.Status().Update(ctx, org); err != nil {
		return err // un conflit relance la réconciliation sur la version à jour
	}
	if status == metav1.ConditionFalse {
		return fmt.Errorf("%s", msg) // relance avec délai croissant
	}
	return nil
}

// mergeLabels ajoute les étiquettes voulues sans effacer celles posées par d'autres.
func mergeLabels(m *metav1.ObjectMeta, want map[string]string) {
	if m.Labels == nil {
		m.Labels = map[string]string{}
	}
	for k, v := range want {
		m.Labels[k] = v
	}
}

// SetupWithManager déclare les objets surveillés : toute dérive d'un objet possédé
// relance la réconciliation de son organisation.
func (r *OrganizationReconciler) SetupWithManager(mgr ctrl.Manager) error {
	proj := &unstructured.Unstructured{}
	proj.SetGroupVersionKind(resources.AppProjectGVK)
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.Organization{}).
		Owns(&corev1.Namespace{}).
		Owns(&corev1.ResourceQuota{}).
		Owns(&corev1.LimitRange{}).
		Owns(&networkingv1.NetworkPolicy{}).
		Owns(proj).
		Named("organization").
		Complete(r)
}
