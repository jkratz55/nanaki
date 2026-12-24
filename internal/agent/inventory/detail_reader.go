package inventory

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"regexp"
	"strings"
	"time"

	"go.uber.org/zap"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	keyCACertificate = "ca.crt" // which cert-manager writes if it knows the CA

	// unwatchedInterval is how often a Secret is read that has no Certificate.
	unwatchedInterval = 5 * time.Minute
	// detailRetryInterval is how long to wait after something could not be read.
	detailRetryInterval = time.Minute
)

// masterGroupPatterns find the name of the Sentinel group in the chart's scripts and in a
// configuration for Sentinel that somebody has written themselves.
var masterGroupPatterns = []struct {
	key     string
	pattern *regexp.Regexp
}{
	{"init.sh", regexp.MustCompile(`(?m)^\s*MASTER_GROUP="([\w.-]+)"`)},
	{"sentinel.conf", regexp.MustCompile(`(?m)^\s*sentinel monitor ([\w.-]+)\s`)},
}

// detail is something that was read, or that could not be.
type detail[T any] struct {
	isKnown bool      // false in the zero value, which nobody has tried to read
	version string    // of what it depends on
	until   time.Time // when to read it again even so; zero means never
	value   T
}

func (d detail[T]) isCurrent(version string, now time.Time) bool {
	return d.isKnown && d.version == version && (d.until.IsZero() || now.Before(d.until))
}

// detailReader reads the Secrets and ConfigMaps that say something about instances. It
// does so only when they may have changed, which other objects tell. Of the Secrets it
// keeps nothing secret.
type detailReader struct {
	live         client.Reader
	certificates map[types.NamespacedName]detail[certificateDetails]
	groups       map[types.NamespacedName]detail[string]
	logger       *zap.Logger
}

func newDetailReader(live client.Reader, logger *zap.Logger) *detailReader {
	return &detailReader{
		live: live, logger: logger,
		certificates: map[types.NamespacedName]detail[certificateDetails]{}, groups: map[types.NamespacedName]detail[string]{},
	}
}

// at returns the details that go with the objects. What nobody asks for until finish is
// called is forgotten.
func (r *detailReader) at(ctx context.Context, objects *objects, now time.Time) *detailsAt {
	return &detailsAt{
		ctx: ctx, reader: r, objects: objects, now: now,
		certificates: map[types.NamespacedName]detail[certificateDetails]{}, groups: map[types.NamespacedName]detail[string]{},
	}
}

func (r *detailReader) readCertificate(ctx context.Context, name types.NamespacedName) (certificateDetails, error) {
	found := &corev1.Secret{}
	if err := r.live.Get(ctx, name, found); err != nil {
		return certificateDetails{}, err
	}
	details := certificateDetails{caPEM: certificatesIn(found.Data[keyCACertificate])}
	if details.caPEM == "" && len(found.Data[keyCACertificate]) > 0 {
		r.logger.Warn("the CA certificate of an instance cannot be read", zap.Stringer("secret", name))
	}
	if block, _ := pem.Decode(found.Data[corev1.TLSCertKey]); block != nil {
		if leaf, err := x509.ParseCertificate(block.Bytes); err == nil {
			details.notAfter = &metav1.Time{Time: leaf.NotAfter}
		}
	}
	return details, nil
}

// certificatesIn returns the certificates of a PEM file, and nothing else. Anybody who may
// write the Secret decides what is in it, and there may be a comment or a key beside them.
func certificatesIn(data []byte) string {
	var result strings.Builder
	for {
		var block *pem.Block
		if block, data = pem.Decode(data); block == nil {
			return result.String()
		}
		if _, err := x509.ParseCertificate(block.Bytes); err == nil && block.Type == "CERTIFICATE" {
			result.Write(pem.EncodeToMemory(&pem.Block{Type: block.Type, Bytes: block.Bytes}))
		}
	}
}

func (r *detailReader) readMasterGroup(ctx context.Context, release types.NamespacedName) (string, error) {
	scripts := &corev1.ConfigMap{}
	key := client.ObjectKey{Namespace: release.Namespace, Name: naming.RedisConfigMap(release.Name)}
	if err := r.live.Get(ctx, key, scripts); err != nil {
		return "", err
	}
	for _, place := range masterGroupPatterns {
		if match := place.pattern.FindStringSubmatch(scripts.Data[place.key]); match != nil {
			return match[1], nil
		}
	}
	return naming.SentinelMasterGroup, nil
}

// detailsAt is the detailSource for one look at the cluster.
type detailsAt struct {
	ctx          context.Context //nolint:containedctx // It lives no longer than the call it is made for.
	reader       *detailReader
	objects      *objects
	now          time.Time
	certificates map[types.NamespacedName]detail[certificateDetails]
	groups       map[types.NamespacedName]detail[string]
}

// certificate implements detailSource. cert-manager counts how often it has issued a
// certificate, so the Secret is read once for each number.
func (d *detailsAt) certificate(secret types.NamespacedName) certificateDetails {
	version, until := "", d.now.Add(unwatchedInterval)
	source := d.objects.certificates[secret]
	if source != nil {
		if source.Status.Revision == nil {
			return certificateDetails{} // not issued yet
		}
		version, until = fmt.Sprintf("%s/%d", source.UID, *source.Status.Revision), time.Time{}
	}
	known := d.reader.certificates[secret]
	if !known.isCurrent(version, d.now) {
		details, err := d.reader.readCertificate(d.ctx, secret)
		if err != nil {
			d.reader.logger.Warn("cannot read the certificate of an instance", zap.Stringer("secret", secret), zap.Error(err))
			details, until = known.value, d.now.Add(detailRetryInterval)
		}
		known = detail[certificateDetails]{isKnown: true, version: version, until: until, value: details}
	}
	d.certificates[secret] = known
	details := known.value
	if source != nil && source.Status.NotAfter != nil {
		details.notAfter = source.Status.NotAfter
	}
	return details
}

// masterGroup implements detailSource. The chart puts a checksum of its scripts into the
// StatefulSet, so that changes when they do.
func (d *detailsAt) masterGroup(release types.NamespacedName) string {
	version := ""
	statefulSet := types.NamespacedName{Namespace: release.Namespace, Name: naming.RedisStatefulSet(release.Name)}
	if found := d.objects.statefulSets[statefulSet]; found != nil {
		version = fmt.Sprintf("%s/%d", found.UID, found.Generation)
	}
	known := d.reader.groups[release]
	if !known.isCurrent(version, d.now) {
		group, err := d.reader.readMasterGroup(d.ctx, release)
		known = detail[string]{isKnown: true, version: version, value: group}
		if err != nil {
			d.reader.logger.Warn("cannot read the configuration of an instance; assuming the default",
				logging.Instance(release.Namespace, release.Name), zap.Error(err))
			known.value, known.until = naming.SentinelMasterGroup, d.now.Add(detailRetryInterval)
		}
	}
	d.groups[release] = known
	return known.value
}

// finish makes the reader remember what was asked for, and nothing else.
func (d *detailsAt) finish() {
	d.reader.certificates, d.reader.groups = d.certificates, d.groups
}
