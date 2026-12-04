// Package main is the entry point for the Resend Terraform provider.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/mattoddie/terraform-provider-resend/internal/provider"
)

// version is set at build time via ldflags.
var version = "dev"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "run the provider with support for debuggers such as delve")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/mattoddie/resend",
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err.Error())
	}
}
