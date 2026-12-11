PROFILE ?= lite
ANSIBLE = cd infra/ansible && ansible-playbook -i ../../generated/ansible/$(PROFILE).yml

.PHONY: run test build generate check firewall-test validate lab-up lab-down lab-test segmented-up segmented-down segmented-test vms up
run:
	go run ./cmd/server
test:
	go test ./...
build:
	go build -o bin/klyro ./cmd/server

generate:
	go run ./tools/bentengctl generate
check:
	go run ./tools/bentengctl check
firewall-test:
	sh tests/network/run.sh
validate:
	sh scripts/validate.sh

lab-up:
	docker compose -f lab/compose.yml up -d --build
lab-down:
	docker compose -f lab/compose.yml down
lab-test:
	sh tests/lab_test.sh

segmented-up:
	docker compose -f lab/segmented/compose.yml up -d --build
segmented-down:
	docker compose -f lab/segmented/compose.yml down -v
segmented-test:
	sh tests/segmented_test.sh

vms: check
	terraform -chdir=infra/terraform init
	terraform -chdir=infra/terraform apply -var profile=$(PROFILE)
up: check
	$(ANSIBLE) site.yml --ask-vault-pass
