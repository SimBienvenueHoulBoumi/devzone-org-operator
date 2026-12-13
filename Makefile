# Commandes de développement de l'opérateur.
CONTROLLER_GEN ?= go run sigs.k8s.io/controller-tools/cmd/controller-gen@latest
SETUP_ENVTEST  ?= go run sigs.k8s.io/controller-runtime/tools/setup-envtest@latest
ENVTEST_K8S    ?= 1.33.x
IMG            ?= devzone-org-operator:dev
PROFILE        ?= devzone

.PHONY: generate fmt vet test build docker-build deploy

generate: ## Code de copie, CRD et droits générés depuis les annotations du code
	$(CONTROLLER_GEN) rbac:roleName=devzone-org-operator crd object paths=./... \
		output:crd:artifacts:config=config/crd output:rbac:artifacts:config=config/rbac

fmt:
	gofmt -l -w .

vet:
	go vet ./...

test: ## Tests unitaires + tests du contrôleur contre une vraie API Kubernetes (envtest)
	KUBEBUILDER_ASSETS="$$($(SETUP_ENVTEST) use $(ENVTEST_K8S) -p path)" go test ./... -count=1

build:
	CGO_ENABLED=0 go build -o bin/manager ./cmd/manager

docker-build: ## Construit l'image directement dans le cluster minikube
	minikube image build -p $(PROFILE) -t $(IMG) .

deploy:
	kubectl --context $(PROFILE) apply -k config/default
