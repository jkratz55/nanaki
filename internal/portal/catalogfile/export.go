package catalogfile

import (
	"context"

	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// Export reads everything that a File can contain, as of one moment.
func Export(ctx context.Context, store *db.Store) (File, error) {
	file := File{FormatVersion: formatVersion}
	err := store.WithSnapshot(ctx, func(queries *dbgen.Queries) error {
		for _, read := range []func(context.Context, *dbgen.Queries) error{
			file.readCostCenters, file.readTeams, file.readVersions, file.readConfigKeys, file.readClusters,
			file.readEnvironments, file.readAdmins,
		} {
			if err := read(ctx, queries); err != nil {
				return err
			}
		}
		return nil
	})
	return file, err
}
