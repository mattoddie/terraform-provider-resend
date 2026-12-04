package tfx

import (
	identityschema "github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
)

// IDIdentitySchema is the shared resource identity schema: a single id
// string, required for import by identity, with the given description.
func IDIdentitySchema(description string) identityschema.Schema {
	return identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"id": identityschema.StringAttribute{RequiredForImport: true, Description: description},
		},
	}
}
