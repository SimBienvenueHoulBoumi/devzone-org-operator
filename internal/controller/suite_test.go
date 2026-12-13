package controller

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	platformv1alpha1 "github.com/SimBienvenueHoulBoumi/devzone-org-operator/api/v1alpha1"
	"github.com/SimBienvenueHoulBoumi/devzone-org-operator/internal/resources"
)

var (
	k8sClient client.Client
	testCtx   context.Context
)

// TestMain démarre une vraie API Kubernetes (envtest) et le contrôleur une seule fois.
func TestMain(m *testing.M) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		// envtest absent : les tests de ce paquet sont sautés (voir make test).
		os.Exit(0)
	}
	env := &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join("..", "..", "config", "crd"), "testdata"},
		ErrorIfCRDPathMissing: true,
	}
	cfg, err := env.Start()
	if err != nil {
		panic(err)
	}
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = platformv1alpha1.AddToScheme(scheme)

	mgr, err := ctrl.NewManager(cfg, ctrl.Options{Scheme: scheme, Metrics: metricsserver.Options{BindAddress: "0"}})
	if err != nil {
		panic(err)
	}
	r := &OrganizationReconciler{Client: mgr.GetClient(), Scheme: scheme, Config: resources.Config{
		ArgoCDNamespace:   "argocd",
		IngressNamespaces: []string{"traefik"},
		DefaultQuota:      resources.Quota{CPU: resource.MustParse("2"), Memory: resource.MustParse("4Gi"), Pods: 20},
	}}
	if err := r.SetupWithManager(mgr); err != nil {
		panic(err)
	}
	var cancel context.CancelFunc
	testCtx, cancel = context.WithCancel(context.Background())
	go func() { _ = mgr.Start(testCtx) }()
	k8sClient, _ = client.New(cfg, client.Options{Scheme: scheme})
	_ = k8sClient.Create(testCtx, &corev1.Namespace{ObjectMeta: ctrl.ObjectMeta{Name: "argocd"}})

	code := m.Run()
	cancel()
	_ = env.Stop()
	os.Exit(code)
}

// eventually relance f jusqu'à ce qu'elle réussisse ou que le délai expire.
func eventually(t *testing.T, f func() error) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		err := f()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
