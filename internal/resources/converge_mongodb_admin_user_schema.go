package resources

import (
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var convergeMongoDBAdminUserBuilder = capellaschema.NewSchemaBuilder("convergeMongoDBAdminUser", "ConvergeMongoDBUser")

// ConvergeMongoDBAdminUserSchema returns the schema for the Converge MongoDB admin user resource.
func ConvergeMongoDBAdminUserSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", convergeMongoDBAdminUserBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "project_id", convergeMongoDBAdminUserBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "cluster_id", convergeMongoDBAdminUserBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "name", convergeMongoDBAdminUserBuilder, stringAttribute([]string{computed, useStateForUnknown}))
	capellaschema.AddAttr(attrs, "database", convergeMongoDBAdminUserBuilder, stringAttribute([]string{computed, useStateForUnknown}))

	roleAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(roleAttrs, "role", convergeMongoDBAdminUserBuilder, stringAttribute([]string{computed}), "ConvergeMongoDBRole")
	capellaschema.AddAttr(roleAttrs, "database", convergeMongoDBAdminUserBuilder, stringAttribute([]string{computed}), "ConvergeMongoDBRole")

	// A reset puts back the root role, so roles and password are left unknown on an update.
	capellaschema.AddAttr(attrs, "roles", convergeMongoDBAdminUserBuilder, &schema.ListNestedAttribute{
		Computed: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: roleAttrs,
		},
	})
	capellaschema.AddAttr(attrs, "password", convergeMongoDBAdminUserBuilder, stringAttribute([]string{computed, sensitive}))

	// reset isn't in the OpenAPI spec, it's how Terraform asks for a reset, so it can't use AddAttr.
	// It's Computed so that removing it from the configuration keeps the last value instead of planning an update.
	attrs["reset"] = &schema.Int64Attribute{
		Optional: true,
		Computed: true,
		MarkdownDescription: "Change this value, for example by incrementing it, to reset the admin user. " +
			"A reset gives it a new password, restores its `root` role on the `admin` database and recreates it if it was removed. " +
			"Setting it on create or removing it doesn't reset the admin user.",
	}

	return schema.Schema{
		MarkdownDescription: "Manages the MongoDB admin user of a cluster that runs Converge for MongoDB. " +
			"A cluster has one admin user and it can't be deleted, so destroying this resource only removes it from the Terraform state, " +
			"and creating it on a cluster that already has one takes the existing admin user over without its password. " +
			"Change `reset` to give the admin user a new password.",
		Attributes: attrs,
	}
}
