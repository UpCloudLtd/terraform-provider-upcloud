// Package workflows runs the container registry wait workflows. arazzogen generates them from
// container_registry.arazzo.yaml and the OpenAPI spec of the pinned v9 SDK.
package workflows

//go:generate sh -c "go run ./cmd/arazzogen -in container_registry.arazzo.yaml -spec \"$(go list -m -f '{{.Dir}}' github.com/UpCloudLtd/upcloud-go-api/v9)/generator/openapi/spec.json\" -out container_registry_workflows_gen.go"
