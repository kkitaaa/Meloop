.PHONY: test-social test-post test-ml lint-api

test-social:
	cd services/social-service && go test ./... -cover

test-post:
	cd services/post-service && go test ./... -cover

test-ml:
	cd ml-service && python -m pytest -c pytest.ini tests

lint-api:
	npx --yes @redocly/cli lint services/api-gateway/openapi.yaml
