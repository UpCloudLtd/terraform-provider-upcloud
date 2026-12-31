TEST?=$$(go list ./... |grep -v 'vendor')
GOFMT_FILES?=$$(find . -name '*.go' |grep -v vendor)
WEBSITE_REPO=github.com/hashicorp/terraform-website

PACKAGE=$(shell env GO111MODULE=on go list)
GIT_VERSION?=$(shell git describe --tags --always --dirty --match=v* 2> /dev/null || \
			cat $(CURDIR)/.version 2> /dev/null || echo v0)
VERSION=$(shell echo $(GIT_VERSION) | sed 's/^v//' | sed 's/-.*//')

PROVIDER_HOSTNAME=registry.upcloud.com
PROVIDER_NAMESPACE=upcloud
PROVIDER_TYPE=upcloud
PROVIDER_TARGET=$(shell go env GOOS)_$(shell go env GOARCH)
PROVIDER_PATH=~/.terraform.d/plugins/$(PROVIDER_HOSTNAME)/$(PROVIDER_NAMESPACE)/$(PROVIDER_TYPE)/$(VERSION)/$(PROVIDER_TARGET)

TOOLS_DIR:=$(CURDIR)/.ci/bin

# Keep below timeout-minutes in .github/workflows/acctest.yml, so that a hanging test fails with a stack trace instead of CI cancelling the job.
TESTACC_GROUP_TIMEOUT?=70m

default: build

build: fmtcheck
	@mkdir -p $(PROVIDER_PATH)
	go build \
		-tags release \
		-ldflags '-X $(PACKAGE)/internal/config.Version=$(GIT_VERSION)' \
		-o $(PROVIDER_PATH)/terraform-provider-$(PROVIDER_NAMESPACE)_v$(VERSION)

generate:
	go generate ./...

test: fmtcheck
	@echo "Running unit tests (excluding acceptance tests in upcloud/)"
	go test $$(go list ./... | grep -v 'vendor' | grep -vE '/upcloud($|/)') $(TESTARGS) -v -timeout=20m -parallel=4 -count=1

testacc: fmtcheck
	@echo "Running all acceptance tests..."
	TF_ACC=1 go test ./upcloud/... $(TESTARGS) -v -parallel=14 -timeout=240m

testacc-provider: fmtcheck
	@echo "Running acceptance tests in ./upcloud only..."
	TF_ACC=1 go test ./upcloud $(TESTARGS) -v -parallel=14 -timeout=$(TESTACC_GROUP_TIMEOUT)

testacc-kubernetes:
	@echo "Running acceptance tests in ./upcloud/kubernetes only..."
	TF_ACC=1 go test ./upcloud/kubernetes $(TESTARGS) -v -parallel=4 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)

testacc-database:
	@echo "Running acceptance tests in ./upcloud/database only..."
	TF_ACC=1 go test ./upcloud/database $(TESTARGS) -v -parallel=4 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)

testacc-managedobjectstorage:
	@echo "Running acceptance tests in ./upcloud/managedobjectstorage only..."
	TF_ACC=1 go test ./upcloud/managedobjectstorage $(TESTARGS) -v -parallel=4 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)
	
testacc-server:
	@echo "Running acceptance tests in ./upcloud/server only..."
	TF_ACC=1 go test ./upcloud/server $(TESTARGS) -v -parallel=16 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)

testacc-network:
	@echo "Running acceptance tests in ./upcloud/network only..."
	TF_ACC=1 go test ./upcloud/network $(TESTARGS) -v -parallel=4 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)

testacc-cloud:
	@echo "Running acceptance tests in ./upcloud/cloud only..."
	TF_ACC=1 go test ./upcloud/cloud $(TESTARGS) -v -parallel=4 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)

testacc-filestorage:
	@echo "Running acceptance tests in ./upcloud/filestorage only..."
	TF_ACC=1 go test ./upcloud/filestorage $(TESTARGS) -v -parallel=4 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)

testacc-ip:
	@echo "Running acceptance tests in ./upcloud/ip only..."
	TF_ACC=1 go test ./upcloud/ip $(TESTARGS) -v -parallel=4 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)

testacc-storage:
	@echo "Running acceptance tests in ./upcloud/storage only..."
	TF_ACC=1 go test ./upcloud/storage $(TESTARGS) -v -parallel=4 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)

testacc-firewall:
	@echo "Running acceptance tests in ./upcloud/firewall only..."
	TF_ACC=1 go test ./upcloud/firewall $(TESTARGS) -v -parallel=4 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)

testacc-gateway:
	@echo "Running acceptance tests in ./upcloud/gateway only..."
	TF_ACC=1 go test ./upcloud/gateway $(TESTARGS) -v -parallel=4 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)

testacc-loadbalancer:
	@echo "Running acceptance tests in ./upcloud/loadbalancer only..."
	TF_ACC=1 go test ./upcloud/loadbalancer $(TESTARGS) -v -parallel=4 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)

testacc-networkpeering:
	@echo "Running acceptance tests in ./upcloud/networkpeering only..."
	TF_ACC=1 go test ./upcloud/networkpeering $(TESTARGS) -v -parallel=4 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)

testacc-router:
	@echo "Running acceptance tests in ./upcloud/router only..."
	TF_ACC=1 go test ./upcloud/router $(TESTARGS) -v -parallel=4 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)

testacc-servergroup:
	@echo "Running acceptance tests in ./upcloud/servergroup only..."
	TF_ACC=1 go test ./upcloud/servergroup $(TESTARGS) -v -parallel=4 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)

testacc-tag:
	@echo "Running acceptance tests in ./upcloud/tag only..."
	TF_ACC=1 go test ./upcloud/tag $(TESTARGS) -v -parallel=4 -count=1 -timeout=$(TESTACC_GROUP_TIMEOUT)

vet:
	@echo "go vet ."
	@go vet $$(go list ./... | grep -v vendor/) ; if [ $$? -ge 1 ]; then \
		echo ""; \
		echo "Vet found suspicious constructs. Please check the reported constructs"; \
		echo "and fix them if necessary before submitting the code for review."; \
		exit 1; \
	fi

fmt:
	gofmt -w $(GOFMT_FILES)

fmtcheck:
	@sh -c "'$(CURDIR)/scripts/gofmtcheck.sh'"

errcheck:
	@sh -c "'$(CURDIR)/scripts/errcheck.sh'"

test-compile:
	@if [ "$(TEST)" = "./..." ]; then \
		echo "ERROR: Set TEST to a specific package. For example,"; \
		echo "  make test-compile TEST=./aws"; \
		exit 1; \
	fi
	go test -c $(TEST) $(TESTARGS)

update-deps:
	go mod vendor

install-tools:
	cd .ci/tools && GOBIN=$(TOOLS_DIR) go install github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs

docs: install-tools
	terraform fmt -recursive examples/
	$(TOOLS_DIR)/tfplugindocs --blocks-section
	./scripts/group-docs.sh

release-notes: CHANGELOG_HEADER = ^\#\# \[
release-notes: CHANGELOG_VERSION = $(subst v,,$(VERSION))
release-notes:
	@awk \
		'/${CHANGELOG_HEADER}${CHANGELOG_VERSION}/ { flag = 1; next } \
		/${CHANGELOG_HEADER}/ { if ( flag ) { exit; } } \
		flag { if ( n ) { print prev; } n++; prev = $$0 }' \
		CHANGELOG.md

.PHONY: build generate test testacc vet fmt fmtcheck errcheck test-compile update-deps website website-test build_0_12 install-tools docs release-notes
