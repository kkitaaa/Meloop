.PHONY: test-social test-post test-ml lint-api

test-social:
	cd services/social-service && go test ./... -cover

test-post:
	bash services/post-service/check-coverage.sh
test-ml:
	cd ml-service && python -m pytest -c pytest.ini tests

test-ml:
	cd ml-service && python -m pytest -c pytest.ini tests

lint-api:
	npx --yes @redocly/cli lint services/api-gateway/openapi.yaml
