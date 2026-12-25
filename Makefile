# Makefile for the SDN controller.
#
# Run "make" or "make help" to list the available targets.

# The Go module lives in controller/; "go -C dir" runs go as if started there.
GO       := go -C controller
TOPOLOGY ?= topology/topology.py

.PHONY: help build run run-race test test-race vet fmt fmt-check check \
        topo topo-leafspine mn-clean clean lab lab-leafspine lab-stop

.DEFAULT_GOAL := help

## help: list the available targets
help:
	@echo "Usage: make <target>"
	@echo
	@grep -E '^## ' $(MAKEFILE_LIST) | sed -e 's/^## /  /' | column -t -s ':'

## build: compile the controller into controller/bin/controller
build:
	$(GO) build -o bin/controller ./cmd/controller

## run: start the controller
run:
	$(GO) run ./cmd/controller

## run-race: start the controller with the race detector
run-race:
	$(GO) run -race ./cmd/controller

## test: run the unit tests
test:
	$(GO) test ./...

## test-race: run the unit tests with the race detector
test-race:
	$(GO) test -race ./...

## vet: report suspicious code (go vet)
vet:
	$(GO) vet ./...

## fmt: format all Go files in place
fmt:
	gofmt -w controller

## fmt-check: fail if any Go file is not formatted
fmt-check:
	@unformatted=$$(gofmt -l controller); \
	if [ -n "$$unformatted" ]; then \
		echo "These files are not formatted (run 'make fmt'):"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

## check: everything that must pass before a commit (fmt-check, vet, test-race)
check: fmt-check vet test-race

## topo: start the Mininet topology (TOPOLOGY=... to choose another one)
topo:
	sudo python3 $(TOPOLOGY)

## topo-leafspine: start the leaf-spine topology
topo-leafspine:
	$(MAKE) topo TOPOLOGY=topology/leafspine.py

## mn-clean: clean up after Mininet exits unexpectedly
mn-clean:
	sudo mn -c

## clean: remove build output
clean:
	rm -rf controller/bin

LAB_SESSION := sdn

LAB_SESSION := sdn

## lab: controller and topology side by side in tmux (TOPOLOGY=... to choose)
lab:
	-@tmux kill-session -t $(LAB_SESSION) 2>/dev/null
	tmux new-session -d -s $(LAB_SESSION) -x 200 -y 50 \
		'$(GO) run -race ./cmd/controller 2>&1 | tee controller.log'
	tmux set-option -t $(LAB_SESSION) mouse on
	tmux set-option -t $(LAB_SESSION) remain-on-exit on
	tmux split-window -h -t $(LAB_SESSION) \
		'until ss -ltn | grep -q ":6653 "; do sleep 0.5; done; sudo python3 $(TOPOLOGY)'
	tmux attach -t $(LAB_SESSION)

## lab-leafspine: same as lab, with the leaf-spine topology
lab-leafspine:
	$(MAKE) lab TOPOLOGY=topology/leafspine.py

## lab-stop: close the tmux session and clean up Mininet
lab-stop:
	-tmux kill-session -t $(LAB_SESSION)
	sudo mn -c