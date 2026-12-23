package httpapi

import (
	"context"

	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

// licenceHandler shows how much of the Dragonfly licence is in use (SPEC §13.10).
type licenceHandler struct {
	store  *db.Store
	access *access
	limits config.DragonflyConfig
}

// GetDragonflyLicense returns the vCPUs that count, and the instances that need them.
func (h *licenceHandler) GetDragonflyLicense(
	ctx context.Context, _ apigen.GetDragonflyLicenseRequestObject,
) (apigen.GetDragonflyLicenseResponseObject, error) {
	if err := h.access.toRead(ctx, authz.CatalogManage, authz.Resource{}); err != nil {
		return nil, err
	}
	var usage instances.LicenceUsage
	err := h.store.WithSnapshot(ctx, func(queries *dbgen.Queries) (err error) {
		usage, err = instances.ReadLicenceUsage(ctx, queries)
		return err
	})
	if err != nil {
		return nil, err
	}
	view := apigen.GetDragonflyLicense200JSONResponse{
		Limit: h.limits.LicenseVCPULimit, Enforced: h.limits.EnforceLicenseLimit && h.limits.LicenseVCPULimit > 0,
		Used: usage.Used, Reserved: usage.Reserved,
	}
	view.Instances = convert(usage.Instances, func(row dbgen.ListDragonflyUsageRow) apigen.LicensedInstance {
		return apigen.LicensedInstance{
			ID: parseID(row.ID), Name: row.Name, Cluster: row.ClusterName, Managed: row.Managed,
			Version: orZero(row.Version), Vcpus: int(orZero(row.Vcpus)),
		}
	})
	return view, nil
}
