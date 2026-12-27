#!/usr/bin/env bash
# Construit le chart Helm de l'opérateur depuis config/ (mêmes manifestes que kubectl apply -k config/default),
# pour une installation sans accès à ce dépôt (paquet hors ligne de devzone-agent) :
#   hack/build-chart.sh vX.Y.Z [dossier de sortie, défaut dist]
# Sortie : devzone-org-operator-X.Y.Z.tgz et son .sha256. Seuls l'image et les adresses de Zitadel deviennent des
# valeurs ; le script échoue si une ligne attendue de config/ a changé, pour que le chart ne dérive jamais.
set -euo pipefail

tag="${1:?usage: build-chart.sh vX.Y.Z [dist]}"
out="${2:-dist}"
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "tag $tag: vX.Y.Z expected" >&2; exit 1; }
version="${tag#v}"
command -v helm >/dev/null || { echo "helm not found" >&2; exit 1; }

cd "$(dirname "$0")/.."
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
chart="$work/devzone-org-operator"
mkdir -p "$chart/templates" "$chart/crds" "$out"

cat >"$chart/Chart.yaml" <<YAML
apiVersion: v2
name: devzone-org-operator
description: Synchronizes the Zitadel organizations into namespaces, quotas and limits of the cluster
type: application
version: $version
appVersion: "$tag"
YAML
cat >"$chart/values.yaml" <<YAML
image: ghcr.io/simbienvenuehoulboumi/devzone-org-operator/operator:$tag
zitadelUrl: http://zitadel.zitadel.svc.cluster.local:8080
zitadelHost: zitadel.devzone.internal
YAML

cp config/crd/platform.devzone.io_organizations.yaml "$chart/crds/"
{ cat config/rbac/role.yaml; echo "---"; cat config/rbac/service_account.yaml; } >"$chart/templates/rbac.yaml"

# replace <ligne exacte> <ligne du chart> : exactement une occurrence attendue dans manager.yaml
manager="$(cat config/manager/manager.yaml)"
replace() {
  local n
  n="$(grep -cxF -- "$1" <<<"$manager" || true)"
  [ "$n" = 1 ] || { echo "config/manager/manager.yaml: expected one line \"$1\", found $n" >&2; exit 1; }
  manager="$(awk -v old="$1" -v new="$2" '$0 == old { print new; next } { print }' <<<"$manager")"
}
replace "          image: devzone-org-operator:dev" '          image: {{ .Values.image | quote }}'
replace "            - --zitadel-url=http://zitadel.zitadel.svc.cluster.local:8080" '            - --zitadel-url={{ .Values.zitadelUrl }}'
replace "            - --zitadel-host=zitadel.devzone.internal" '            - --zitadel-host={{ .Values.zitadelHost }}'
printf '%s\n' "$manager" >"$chart/templates/manager.yaml"

# Aucune autre expression de gabarit : le reste des manifestes doit passer tel quel.
for f in "$chart/templates/rbac.yaml" "$chart/crds/"*.yaml; do
  ! grep -q '{{' "$f" || { echo "$f: unexpected template expression" >&2; exit 1; }
done
helm lint "$chart" >/dev/null
helm template devzone-org-operator "$chart" >/dev/null
helm package "$chart" --destination "$out" >/dev/null
archive="devzone-org-operator-$version.tgz"
sum() { if command -v sha256sum >/dev/null; then sha256sum "$@"; else shasum -a 256 "$@"; fi; }
(cd "$out" && sum "$archive" >"$archive.sha256")
echo "$out/$archive"
