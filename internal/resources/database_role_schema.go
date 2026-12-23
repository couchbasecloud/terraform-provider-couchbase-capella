package resources

import (
	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var databaseRoleBuilder = capellaschema.NewSchemaBuilder("databaseRole")

// DatabaseRoleSchema defines the Terraform schema for the database_role resource.
func DatabaseRoleSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "id", databaseRoleBuilder, &schema.StringAttribute{
		Computed: true,
		PlanModifiers: []planmodifier.String{
			stringplanmodifier.UseStateForUnknown(),
		},
	})
	capellaschema.AddAttr(attrs, "name", databaseRoleBuilder, stringAttribute([]string{required, requiresReplace},
		stringvalidator.LengthBetween(2, 32)))
	capellaschema.AddAttr(attrs, "description", databaseRoleBuilder, stringAttribute([]string{optional, computed}))
	capellaschema.AddAttr(attrs, "organization_id", databaseRoleBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "project_id", databaseRoleBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "cluster_id", databaseRoleBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "audit", databaseRoleBuilder, computedAuditAttribute())

	scopeAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(scopeAttrs, "name", databaseRoleBuilder, stringAttribute([]string{required}))
	capellaschema.AddAttr(scopeAttrs, "collections", databaseRoleBuilder, stringListAttribute(optional))

	bucketAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(bucketAttrs, "name", databaseRoleBuilder, stringAttribute([]string{required}))
	capellaschema.AddAttr(bucketAttrs, "scopes", databaseRoleBuilder, &schema.ListNestedAttribute{
		Optional: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: scopeAttrs,
		},
	})

	resourcesAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(resourcesAttrs, "buckets", databaseRoleBuilder, &schema.ListNestedAttribute{
		Optional: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: bucketAttrs,
		},
	})

	// Fallback descriptions until the published spec exposes these fields.
	catalogsAttr := stringSetAttribute(optional)
	catalogsAttr.MarkdownDescription = "The external catalogs to grant catalog-scoped privileges (group `catalog`) on. `*` grants every catalog. Required for those privileges and rejected for any other."
	capellaschema.AddAttr(resourcesAttrs, "catalogs", databaseRoleBuilder, catalogsAttr)
	credentialsAttr := stringSetAttribute(optional)
	credentialsAttr.MarkdownDescription = "The external credential IDs to grant credential-scoped privileges (group `credential`), such as `credentialConsumer`, on. Wildcards (`*`) and internal credentials prefixed `cbc-` are rejected. Required for those privileges and rejected for any other."
	capellaschema.AddAttr(resourcesAttrs, "credentials", databaseRoleBuilder, credentialsAttr)

	accessAttrs := make(map[string]schema.Attribute)
	privilegesAttr := stringSetAttribute(required)
	privilegesAttr.Validators = append(privilegesAttr.Validators, setvalidator.SizeAtLeast(1))
	capellaschema.AddAttr(accessAttrs, "privileges", databaseRoleBuilder, privilegesAttr)
	capellaschema.AddAttr(accessAttrs, "resources", databaseRoleBuilder, &schema.SingleNestedAttribute{
		Optional:   true,
		Attributes: resourcesAttrs,
	})

	// SizeAtLeast rejects `access = []`, which satisfies Required but sends a role
	// with no privileges at all.
	capellaschema.AddAttr(attrs, "access", databaseRoleBuilder, &schema.ListNestedAttribute{
		Required: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: accessAttrs,
		},
		Validators: []validator.List{
			listvalidator.SizeAtLeast(1),
		},
	})

	return schema.Schema{
		MarkdownDescription: "Resource to create and manage a database user role for a cluster. Database roles define reusable sets of privileges that can be assigned to database credentials.",
		Attributes:          attrs,
	}
}
