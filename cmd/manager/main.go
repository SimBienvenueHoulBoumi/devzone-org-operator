// Commande manager : démarre la synchronisation Zitadel et le contrôleur des organisations.
package main

import (
	"flag"
	"os"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	platformv1alpha1 "github.com/SimBienvenueHoulBoumi/devzone-org-operator/api/v1alpha1"
	"github.com/SimBienvenueHoulBoumi/devzone-org-operator/internal/controller"
	"github.com/SimBienvenueHoulBoumi/devzone-org-operator/internal/resources"
	orgsync "github.com/SimBienvenueHoulBoumi/devzone-org-operator/internal/sync"
	"github.com/SimBienvenueHoulBoumi/devzone-org-operator/internal/zitadel"
)

func main() {
	var (
		zitadelURL, zitadelHost, tokenFile string
		argocdNS, ingressNS, excludeIDs    string
		quotaCPU, quotaMemory              string
		quotaPods                          int64
		interval                           time.Duration
		metricsAddr, probeAddr             string
	)
	flag.StringVar(&zitadelURL, "zitadel-url", "", "adresse interne de Zitadel (obligatoire)")
	flag.StringVar(&zitadelHost, "zitadel-host", "", "domaine externe de Zitadel, envoyé en en-tête Host")
	flag.StringVar(&tokenFile, "zitadel-token-file", "/var/run/secrets/zitadel/pat", "fichier du jeton d'accès Zitadel")
	flag.DurationVar(&interval, "sync-interval", 30*time.Second, "intervalle de synchronisation avec Zitadel")
	flag.StringVar(&excludeIDs, "exclude-org-ids", "", "organisations Zitadel ignorées (séparées par des virgules)")
	flag.StringVar(&argocdNS, "argocd-namespace", "argocd", "namespace des AppProject Argo CD")
	flag.StringVar(&ingressNS, "ingress-namespaces", "traefik", "namespaces autorisés à joindre les organisations")
	flag.StringVar(&quotaCPU, "default-quota-cpu", "2", "quota CPU par défaut d'une organisation")
	flag.StringVar(&quotaMemory, "default-quota-memory", "4Gi", "quota mémoire par défaut d'une organisation")
	flag.Int64Var(&quotaPods, "default-quota-pods", 20, "nombre de pods maximal par défaut")
	flag.StringVar(&metricsAddr, "metrics-bind-address", ":8080", "adresse des métriques")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "adresse des sondes de santé")
	opts := zap.Options{}
	opts.BindFlags(flag.CommandLine)
	flag.Parse()
	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))
	log := ctrl.Log.WithName("manager")

	if zitadelURL == "" {
		log.Error(nil, "--zitadel-url est obligatoire")
		os.Exit(2)
	}
	cpu, err := resource.ParseQuantity(quotaCPU)
	if err != nil {
		log.Error(err, "quota CPU invalide")
		os.Exit(2)
	}
	mem, err := resource.ParseQuantity(quotaMemory)
	if err != nil {
		log.Error(err, "quota mémoire invalide")
		os.Exit(2)
	}

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = platformv1alpha1.AddToScheme(scheme)

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsserver.Options{BindAddress: metricsAddr},
		HealthProbeBindAddress: probeAddr,
		LeaderElection:         true,
		LeaderElectionID:       "devzone-org-operator.platform.devzone.io",
	})
	if err != nil {
		log.Error(err, "création du manager")
		os.Exit(1)
	}

	reconciler := &controller.OrganizationReconciler{
		Client: mgr.GetClient(),
		Scheme: scheme,
		Config: resources.Config{
			ArgoCDNamespace:   argocdNS,
			IngressNamespaces: splitList(ingressNS),
			DefaultQuota:      resources.Quota{CPU: cpu, Memory: mem, Pods: quotaPods},
		},
	}
	if err := reconciler.SetupWithManager(mgr); err != nil {
		log.Error(err, "enregistrement du contrôleur")
		os.Exit(1)
	}

	exclude := map[string]bool{}
	for _, id := range splitList(excludeIDs) {
		exclude[id] = true
	}
	if err := mgr.Add(&orgsync.Syncer{
		Client:     mgr.GetClient(),
		Zitadel:    zitadel.NewHTTPClient(zitadelURL, zitadelHost, tokenFile),
		Interval:   interval,
		ExcludeIDs: exclude,
	}); err != nil {
		log.Error(err, "enregistrement de la synchronisation")
		os.Exit(1)
	}

	_ = mgr.AddHealthzCheck("healthz", healthz.Ping)
	_ = mgr.AddReadyzCheck("readyz", healthz.Ping)

	log.Info("démarrage", "zitadel", zitadelURL, "intervalle", interval)
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		log.Error(err, "arrêt du manager")
		os.Exit(1)
	}
}

// splitList découpe une liste séparée par des virgules en ignorant les éléments vides.
func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
