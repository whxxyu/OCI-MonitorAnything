VERSION ?= 1.0.0
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "")
HUB_LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)
AGENT_LDFLAGS := -s -w -X main.version=$(VERSION)
EMBED_DIR := backend/internal/webui/dist

.PHONY: all frontend hub agent demo test vet clean

all: frontend hub agent

frontend:
	cd frontend && npm ci --no-audit --no-fund && npm run build
	rm -rf $(EMBED_DIR)/*
	cp -r frontend/dist/* $(EMBED_DIR)/
	touch $(EMBED_DIR)/.gitkeep

hub:
	mkdir -p bin
	cd backend && CGO_ENABLED=1 go build -trimpath -ldflags="$(HUB_LDFLAGS)" -o ../bin/oci-ma-hub ./cmd/hub

agent:
	mkdir -p bin
	cd backend && CGO_ENABLED=0 go build -trimpath -ldflags="$(AGENT_LDFLAGS)" -o ../bin/oci-ma-agent ./cmd/agent

demo: frontend hub
	./bin/oci-ma-hub --demo --demo-nodes 2

vet:
	cd backend && go vet ./...

test: vet
	cd backend && go test -race -count=1 ./...
	cd frontend && npx tsc -b

clean:
	rm -rf bin/ frontend/dist/ $(EMBED_DIR)/*
	touch $(EMBED_DIR)/.gitkeep
