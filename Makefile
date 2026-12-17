# Commandes de développement du serveur de notes.
.PHONY: web drawio build test verifier docker exporter dev clean

IMAGE ?= notes-app:latest

web: ## Compile l'interface (écrit dans server/internal/interfaceweb/dist/app)
	cd web && npm ci --no-audit --no-fund && npm run build

drawio: ## Prépare draw.io dans server/internal/interfaceweb/dist/drawio (DRAWIO_WAR=chemin/draw.war, sinon téléchargé ; empreinte vérifiée)
	sh scripts/drawio.sh $(DRAWIO_WAR)

build: web ## Compile le binaire bin/notes avec l'interface intégrée
	go build -trimpath -o bin/notes ./server/cmd/notes

test: ## Lance tous les tests (serveur + interface)
	go test ./...
	cd web && npm test

verifier: ## Formatage, analyse statique, types et tests
	@test -z "$$(gofmt -l server)" || (gofmt -l server; echo "Fichiers Go non formatés"; exit 1)
	go vet ./...
	cd web && npx tsc --noEmit
	$(MAKE) test

docker: ## Construit l'image Docker (amd64, pour le DS224+)
	docker build --platform linux/amd64 -t $(IMAGE) .

exporter: docker ## Exporte l'image dans notes-app.tar (à importer dans Container Manager)
	docker save $(IMAGE) -o notes-app.tar

clean:
	rm -rf bin server/internal/interfaceweb/dist/app server/internal/interfaceweb/dist/drawio notes-app.tar
