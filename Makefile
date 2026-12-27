.PHONY: all cli test linux-local demo local
all: cli
	go build -o bin/boxmyagentd ./cmd/boxmyagentd
cli:
	go build -o bin/boxmyagent ./cmd/boxmyagent
	go build -o bin/boxmyagent-mcp ./cmd/boxmyagent-mcp
test:
	go mod verify
	go vet ./...
	go test -count=1 -race ./...
	python3 -I -B -m unittest discover -s proof/load
	python3 -I -B -m unittest discover -s deploy/install
	python3 -B -m unittest discover -s sdk/python
	python3 -B -m unittest discover -s proof
	python3 -B -m unittest discover -s proof/firecracker
	node --test sdk/typescript/*.test.ts
linux-local:
	sh scripts/linux-build.sh
demo: cli linux-local
	python3 -B scripts/local.py --demo
local: cli linux-local
	python3 -B scripts/local.py

.PHONY: agent-demo agent-ollama agent-local verify verify-linux verify-kind verify-ollama
agent-demo: cli linux-local
	python3 -B scripts/managed.py
agent-ollama: cli linux-local
	python3 -B scripts/managed.py --ollama
agent-local: cli linux-local
	python3 -B scripts/managed.py --ollama --shell
verify-ollama: agent-ollama
verify-kind:
	proof/kubernetes/kind.sh --guests
.PHONY: verify-fork
verify-fork: linux-local
	go test -race -count=1 -run Fork ./internal/server
	podman machine ssh "cd '$$PWD' && BOXMYAGENT_TEST_FORKCTL='$$PWD/bin/linux/forkctl' python3 -B -m unittest discover -s proof -v"
verify-linux:
	sh scripts/verify-linux.sh
.PHONY: verify-gpu-clients
verify-gpu-clients: cli
	BOXMYAGENT_TEST_GPU_CLIENTS=1 go test -race -count=1 -v -run '^TestGPUServiceClients$$' ./internal/server
	python3 -B -m unittest discover -s proof/gpu
verify: test demo agent-demo verify-gpu-clients docs-test
	python3 -B -m unittest discover -s proof/kubernetes
	proof/kubernetes/validate.sh

.PHONY: docs docs-test docs-reference
docs-reference:
	python3 -I -B website/contract.py
docs:
	python3 -B website/build.py
docs-test:
	python3 -I -B -m unittest discover -s website -v
