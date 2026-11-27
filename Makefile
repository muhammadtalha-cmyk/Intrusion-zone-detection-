.PHONY: build test demo run
build:
	./scripts/build.sh
test:
	CGO_ENABLED=0 go test -mod=vendor ./...
demo:
	./scripts/demo.sh
run:
	./scripts/run.sh
