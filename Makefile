MODULES := control worker-destination

export TEST_DATABASE_URL ?= postgres://postgres:test@127.0.0.1:55432/postgres?sslmode=disable
export TEST_NATS_URL ?= nats://127.0.0.1:54222

.PHONY: check vet test test-up test-down $(MODULES:%=vet-%) $(MODULES:%=test-%)

check: vet test

vet: $(MODULES:%=vet-%)
test: $(MODULES:%=test-%)

$(MODULES:%=vet-%): vet-%:
	cd $* && go vet ./...

$(MODULES:%=test-%): test-%: test-up
	cd $* && go test -race -count=1 -timeout 3m ./...

test-up:
	docker compose -f docker-compose.test.yml up -d --wait

test-down:
	docker compose -f docker-compose.test.yml down -v
