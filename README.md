# devzone-org-operator

Opérateur Kubernetes (Go) qui donne automatiquement à chaque organisation Zitadel son espace
isolé dans le cluster devzone. Aucune action manuelle : une organisation créée dans Zitadel
obtient son espace en moins de 30 secondes ; supprimée ou désactivée, son espace est nettoyé.

## Ce que reçoit chaque organisation

| Objet                             | Rôle                                                                                                                                                                          |
| --------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Namespace `org-<slug>`            | espace de l'organisation, sécurité des pods `baseline`                                                                                                                        |
| `ResourceQuota` `org-quota`       | plafond CPU, mémoire et pods (valeurs par défaut ou propres à l'organisation) ; limites mémoire bornées au double de la mémoire réservée                                      |
| `LimitRange` `org-defaults`       | valeurs par défaut des conteneurs qui ne déclarent rien (request 64Mi / 50m, limite mémoire 512Mi, pas de limite CPU)                                                         |
| `NetworkPolicy` `org-isolation`   | n'accepte que le trafic du namespace et de Traefik : pas de trafic entre organisations                                                                                        |
| `AppProject` Argo CD `org-<slug>` | déploiements limités au namespace, aucune ressource de niveau cluster, rôles `lecture` et `admin` liés aux groupes `<zitadelID>:argocd-lecture` et `<zitadelID>:argocd-admin` |

## Architecture

```
Zitadel ──(API v2, toutes les 30 s)──▶ sync ──▶ Organization (CRD) ──▶ controller ──▶ namespace, quota, réseau, AppProject
```

```
cmd/manager/            point d'entrée : démarre les deux boucles (élection de leader, sondes de santé)
api/v1alpha1/           ressource Organization (platform.devzone.io), la vérité dans le cluster
internal/zitadel/       port Client + adaptateur HTTP (API v2, pagination, jeton relu à chaque appel)
internal/sync/          Zitadel → Organization : création, renommage, suppression, slugs uniques
internal/controller/    Organization → objets Kubernetes, condition Ready, correction des dérives
internal/resources/     fonctions pures qui construisent chaque objet
config/                 CRD et droits générés, déploiement durci, kustomize
```

Choix et raisons :

- **Deux boucles séparées** : `sync` ne connaît que Zitadel et les `Organization` ; `controller` ne
  connaît que les `Organization` et Kubernetes. Chacune se teste seule.
- **Réconciliation plutôt qu'événements** : aucun événement perdu ; après une panne, l'écart est
  rattrapé au passage suivant. Une modification manuelle d'un objet possédé est corrigée.
- **Suppression par `ownerReferences`** : supprimer une `Organization` supprime tous ses objets
  (ramasse-miettes de Kubernetes), sans finalizer à maintenir.
- **Garde-fous de la synchronisation** : elle ne touche qu'aux `Organization` qu'elle a créées
  (étiquette `platform.devzone.io/source=zitadel`) et ne supprime rien quand Zitadel renvoie une
  liste vide (panne plus probable qu'une suppression totale).
- **`zitadelID` et `slug` immuables** (validation CEL) : renommer l'organisation dans Zitadel ne
  déplace pas ses ressources.

```bash
kubectl --context devzone get organizations
# NAME                 NOM      NAMESPACE   PRÊTE
# 403768815244083238   Acme     org-acme    True
```

## Développement

```bash
make test           # tests unitaires + contrôleur contre une vraie API Kubernetes (envtest)
make generate       # CRD, droits et code de copie générés depuis les annotations
make vet fmt build
make docker-build   # construit l'image directement dans minikube (profil devzone)
make deploy         # kubectl apply -k config/default
```

## Sécurité

- Image distroless, utilisateur non root, système de fichiers en lecture seule, aucune capacité Linux.
- Namespace `devzone-system` en sécurité des pods `restricted`.
- Droits Kubernetes limités aux objets gérés (aucune suppression de namespace : c'est le ramasse-miettes qui s'en charge).
- Jeton Zitadel monté depuis le secret `devzone-org-operator-zitadel` (clé `pat`), jamais dans Git.
  Il doit appartenir à un compte machine aux droits minimaux (lecture des organisations).

## Limites connues

- **`NetworkPolicy` sans effet sur le cluster actuel** : minikube tourne sans plugin réseau qui les
  applique (Calico, Cilium). L'isolation réseau entre organisations ne sera réelle qu'après recréation
  du cluster avec `--cni=calico`.
- **Non déployé** : le compte machine Zitadel dédié et son jeton restent à créer (rôle Ansible).
- **Groupes OIDC** : les rôles `lecture` / `admin` des `AppProject` attendent des groupes
  `<zitadelID>:<rôle>` dans le jeton Argo CD ; le branchement Argo CD ↔ Zitadel est l'étape suivante.
- **Rôles par défaut** des nouveaux utilisateurs (portail, Argo CD lecture) : à ajouter à `sync`
  une fois le projet et les rôles créés dans Zitadel.
