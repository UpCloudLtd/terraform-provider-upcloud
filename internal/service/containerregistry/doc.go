// Package containerregistry holds the upcloud_container_registry resources and the
// upcloud_container_registry_credentials ephemeral resource. Each x.yaml becomes x_gen.go.
package containerregistry

//go:generate sh -c "CGO_ENABLED=0 go run github.com/UpCloudLtd/terraform-provider-upcloud/cmd/tfgen \"$(go list -m -f '{{.Dir}}' github.com/UpCloudLtd/upcloud-go-api/v9)\" containerregistry *.yaml"
