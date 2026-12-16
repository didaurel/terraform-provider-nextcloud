// main.go - Terraform provider entry point
//
// This file initializes the Terraform provider and connects it to the
// framework. Terraform invokes this binary as an RPC plugin.
package main

// --provider-name is explicit so doc generation keeps working even if this
// repo is checked out under a directory name other than
// "terraform-provider-nextcloud".
//go:generate go tool tfplugindocs generate --provider-name nextcloud

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/didaurel/terraform-provider-nextcloud/internal/provider"
)

// version and commit are set at build time via -ldflags (see .goreleaser.yml)
var (
	version string = "dev"
	commit  string = "none"
)

func main() {
	var debug bool

	flag.BoolVar(&debug, "debug", false, "set to true to run the provider with support for debuggers like delve")
	flag.Parse()

	log.Printf("terraform-provider-nextcloud version=%s commit=%s", version, commit)

	opts := providerserver.ServeOpts{
		// The provider's registry address (<hostname>/<namespace>/<type>).
		// Local development doesn't read this: dev_overrides in ~/.tofurc
		// maps a source address straight to the built binary.
		Address: "registry.terraform.io/didaurel/nextcloud",
		Debug:   debug,
	}

	err := providerserver.Serve(context.Background(), provider.New(version), opts)
	if err != nil {
		log.Fatal(err.Error())
	}
}
