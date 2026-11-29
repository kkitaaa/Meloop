.PHONY: test-social test-post lint-api

test-social:
	cd services/social-service && go test ./... -cover

test-post:
	bash services/post-service/check-coverage.sh

lint-api:
	npx --yes @redocly/cli lint services/api-gateway/openapi.yaml
