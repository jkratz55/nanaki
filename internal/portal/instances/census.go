package instances

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/jobs"
)

const censusInterval = 30 * time.Second

// Census counts the instances for Prometheus (SPEC §18.2). Every replica counts all of them,
// so whoever adds up the replicas counts too much.
type Census struct {
	store     *db.Store
	limit     int // of vCPUs; 0 if nobody wants to know
	instances *prometheus.Desc
	vcpus     *prometheus.Desc

	mutex sync.Mutex
	// samples is the last count as a whole. With ordinary gauges, a status that no instance
	// has any more would stay, or all of them would be missing for a moment.
	samples []prometheus.Metric
}

// NewCensus returns a Census, whose Job has to run.
func NewCensus(store *db.Store, limits config.DragonflyConfig, registerer prometheus.Registerer) *Census {
	c := &Census{
		store: store, limit: limits.LicenseVCPULimit,
		instances: prometheus.NewDesc("nanaki_portal_instances", "Instances by engine, status and whether Nanaki manages them. "+
			"Every replica reports all of them.", []string{"engine", "status", "managed"}, nil),
		vcpus: prometheus.NewDesc("nanaki_portal_dragonfly_vcpus", "vCPUs that count toward the Dragonfly license (used), and how many "+
			"there may be (limit). Every replica reports all of them.", []string{"kind"}, nil),
	}
	registerer.MustRegister(c)
	return c
}

// Job returns the job that counts.
func (c *Census) Job() jobs.Job {
	return jobs.Job{Name: "instance-census", Every: censusInterval, Run: c.count}
}

func (c *Census) count(ctx context.Context) error {
	var samples []prometheus.Metric
	err := c.store.WithSnapshot(ctx, func(queries *dbgen.Queries) error {
		rows, err := queries.CountInstancesByStatus(ctx)
		if err != nil {
			return fmt.Errorf("count the instances: %w", err)
		}
		for _, row := range rows {
			samples = append(samples, prometheus.MustNewConstMetric(c.instances, prometheus.GaugeValue, float64(row.Count),
				string(row.Engine), row.Status, strconv.FormatBool(row.Managed)))
		}
		if c.limit == 0 {
			return nil
		}
		usage, err := ReadLicenceUsage(ctx, queries)
		if err != nil {
			return fmt.Errorf("count the vCPUs: %w", err)
		}
		samples = append(samples,
			prometheus.MustNewConstMetric(c.vcpus, prometheus.GaugeValue, float64(usage.Used), "used"),
			prometheus.MustNewConstMetric(c.vcpus, prometheus.GaugeValue, float64(c.limit), "limit"))
		return nil
	})
	if err != nil {
		return err
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.samples = samples
	return nil
}

// Describe implements prometheus.Collector.
func (c *Census) Describe(descriptions chan<- *prometheus.Desc) {
	descriptions <- c.instances
	descriptions <- c.vcpus
}

// Collect implements prometheus.Collector.
func (c *Census) Collect(metrics chan<- prometheus.Metric) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	for _, sample := range c.samples {
		metrics <- sample
	}
}
