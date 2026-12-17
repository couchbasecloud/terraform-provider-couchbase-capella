package schema

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/converge"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
)

// ConvergeMongoDBAdminUser maps the couchbase-capella_converge_mongodb_admin_user resource schema data.
type ConvergeMongoDBAdminUser struct {
	OrganizationId types.String `tfsdk:"organization_id"`
	ProjectId      types.String `tfsdk:"project_id"`
	ClusterId      types.String `tfsdk:"cluster_id"`
	Name           types.String `tfsdk:"name"`
	Database       types.String `tfsdk:"database"`
	Roles          types.List   `tfsdk:"roles"`

	// Password is only known after a create or a reset, since the API never returns it on a read.
	Password types.String `tfsdk:"password"`

	// Reset is a Terraform-only trigger, changing it resets the admin user.
	Reset types.Int64 `tfsdk:"reset"`
}

// ConvergeMongoDBRole is a MongoDB role of the admin user.
type ConvergeMongoDBRole struct {
	Role     types.String `tfsdk:"role"`
	Database types.String `tfsdk:"database"`
}

func (r ConvergeMongoDBRole) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"role":     types.StringType,
		"database": types.StringType,
	}
}

// NewConvergeMongoDBAdminUser maps the API admin user to the resource state.
func NewConvergeMongoDBAdminUser(
	ctx context.Context,
	organizationId, projectId, clusterId string,
	user *converge.MongoDBUser,
	knownPassword types.String,
	reset types.Int64,
) (*ConvergeMongoDBAdminUser, diag.Diagnostics) {
	roles := make([]ConvergeMongoDBRole, 0, len(user.Roles))
	for _, role := range user.Roles {
		roles = append(roles, ConvergeMongoDBRole{
			Role:     types.StringValue(role.Role),
			Database: types.StringValue(role.Database),
		})
	}

	rolesList, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: ConvergeMongoDBRole{}.AttributeTypes()}, roles)
	if diags.HasError() {
		return nil, diags
	}

	password := knownPassword
	if user.Password != nil {
		password = types.StringValue(*user.Password)
	}

	return &ConvergeMongoDBAdminUser{
		OrganizationId: types.StringValue(organizationId),
		ProjectId:      types.StringValue(projectId),
		ClusterId:      types.StringValue(clusterId),
		Name:           types.StringValue(user.Name),
		Database:       types.StringValue(user.Database),
		Roles:          rolesList,
		Password:       password,
		Reset:          reset,
	}, nil
}

// Validate checks the IDs in the state, or parses them from the import string.
func (c *ConvergeMongoDBAdminUser) Validate() (map[Attr]string, error) {
	state := map[Attr]basetypes.StringValue{
		OrganizationId: c.OrganizationId,
		ProjectId:      c.ProjectId,
		ClusterId:      c.ClusterId,
	}

	IDs, err := validateSchemaState(state, ClusterId)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrValidatingResource, err)
	}

	return IDs, nil
}
