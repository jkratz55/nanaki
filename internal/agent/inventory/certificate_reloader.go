package inventory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"go.uber.org/zap"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/engine/dragonfly"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	fieldManager = "nanaki-agent"
	// certificateInterval is how often to look at a certificate if nothing has changed. It is
	// also how long to wait after a failure.
	certificateInterval = 5 * time.Minute
	// projectionTime is how long the kubelet may take to bring a changed Secret into the
	// files of running pods.
	projectionTime = 2 * time.Minute
	// reloadTimeout limits connecting to a pod, and the command.
	reloadTimeout = 5 * time.Second
)

// certificateReloader makes managed Dragonfly instances use their certificate when it has
// been renewed, which they do not do by themselves (SPEC §11.9). An annotation on the
// resource says which certificate all pods are known to use.
type certificateReloader struct {
	source     objectReader
	kubernetes client.Client // asks the API server and not a cache
	reload     func(ctx context.Context, address string) error
	// present returns the certificate that a server shows to its clients, encoded in DER.
	present func(ctx context.Context, address string) ([]byte, error)
	wake    <-chan struct{} // has an entry when something in the cluster has changed
	known   map[types.NamespacedName]certificateCheck
	logger  *zap.Logger
}

// certificateCheck is what is remembered about the certificate of an instance.
type certificateCheck struct {
	uid      types.UID // of the instance
	revision string    // of the Certificate, when the Secret was last read
	next     time.Time // when to read the Secret again even if the revision is the same
	pending  string    // the hash of a certificate that the pods may not use yet, or ""
	since    time.Time // when that was first seen
}

func newCertificateReloader(source objectReader, kubernetes client.Client, wake <-chan struct{}, logger *zap.Logger) *certificateReloader {
	return &certificateReloader{
		source: source, kubernetes: kubernetes, reload: reloadCertificate, present: presentedCertificate, wake: wake,
		known: map[types.NamespacedName]certificateCheck{}, logger: logger,
	}
}

func reloadCertificate(ctx context.Context, address string) error {
	server, err := redisconn.Open(ctx, redisconn.Options{Address: address, Timeout: reloadTimeout})
	if err != nil {
		return err
	}
	defer func() { _ = server.Close() }() // The command has succeeded or not.
	return dragonfly.ReloadCertificate(ctx, server)
}

// presentedCertificate connects as a client does. Whether the certificate is to be trusted does
// not matter here, only which one it is.
func presentedCertificate(ctx context.Context, address string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, reloadTimeout)
	defer cancel()
	dialer := &tls.Dialer{Config: &tls.Config{InsecureSkipVerify: true}} //nolint:gosec // See above. Nothing is sent.
	connection, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("ask for the certificate: %w", err)
	}
	defer func() { _ = connection.Close() }()                                    // The handshake was all.
	return connection.(*tls.Conn).ConnectionState().PeerCertificates[0].Raw, nil //nolint:forcetypeassert // Documented by tls.Dialer.
}

// run checks certificates until the context is over.
func (r *certificateReloader) run(ctx context.Context) {
	for {
		pause := time.NewTimer(time.Until(r.check(ctx, time.Now())))
		select {
		case <-ctx.Done():
			pause.Stop()
			return
		case <-r.wake:
			pause.Stop()
		case <-pause.C:
		}
	}
}

// check looks at every instance whose certificate may have changed, one after the other, and
// returns when to do so again.
func (r *certificateReloader) check(ctx context.Context, now time.Time) (next time.Time) {
	next = now.Add(certificateInterval)
	found, err := r.source.read(ctx)
	if err != nil {
		r.logger.Error("cannot read the caches", zap.Error(err))
		return next
	}
	known := map[types.NamespacedName]certificateCheck{}
	for _, resource := range found.dragonflies {
		// Only Nanaki's own resources have the label.
		if resource.Spec.TLSSecretRef == nil || resource.Labels[naming.LabelInstance] == "" || !resource.DeletionTimestamp.IsZero() {
			continue
		}
		name := types.NamespacedName{Namespace: resource.Namespace, Name: resource.Name}
		last := r.known[name]
		if last.uid != resource.UID {
			last = certificateCheck{uid: resource.UID}
		}
		revision := revisionOf(found.certificates[types.NamespacedName{Namespace: resource.Namespace, Name: resource.Spec.TLSSecretRef.Name}])
		if revision != last.revision || !now.Before(last.next) {
			last.revision = revision
			last = r.checkOne(ctx, resource, found, last, now)
		}
		known[name] = last
		if last.next.Before(next) {
			next = last.next
		}
	}
	r.known = known
	return next
}

// revisionOf returns what changes whenever cert-manager issues a certificate, or "" if it is
// not cert-manager that does.
func revisionOf(certificate *foreignapi.Certificate) string {
	if certificate == nil || certificate.Status.Revision == nil {
		return ""
	}
	return fmt.Sprintf("%s/%d", certificate.UID, *certificate.Status.Revision)
}

// checkOne compares the certificate of an instance with the one that its pods use, and lets
// them read it again if necessary.
func (r *certificateReloader) checkOne(
	ctx context.Context, resource *foreignapi.Dragonfly, found *objects, last certificateCheck, now time.Time,
) certificateCheck {
	logger := r.logger.With(logging.Instance(resource.Namespace, resource.Name))
	last.next = now.Add(certificateInterval)
	hash, certificate, err := r.readCertificate(ctx, types.NamespacedName{Namespace: resource.Namespace, Name: resource.Spec.TLSSecretRef.Name})
	if err != nil {
		logger.Warn("cannot read the certificate of an instance", zap.Error(err))
		return last
	}
	if hash == resource.Annotations[naming.AnnotationTLSReloadedHash] {
		last.pending = ""
		return last
	}
	if hash != last.pending {
		last.pending, last.since = hash, now
	}
	if ready := last.since.Add(projectionTime); now.Before(ready) {
		last.next = ready
		return last
	}
	if err := r.reloadAll(ctx, resource, found, certificate); err != nil {
		logger.Warn("not every pod has read the renewed certificate", zap.Error(err), zap.Duration("retry_in_seconds", certificateInterval))
		return last
	}
	if err := r.mark(ctx, resource, hash); err != nil {
		logger.Warn("cannot record that the renewed certificate is in use", zap.Error(err), zap.Duration("retry_in_seconds", certificateInterval))
		return last
	}
	logger.Info("all pods use the present certificate", zap.String("hash", hash))
	last.pending = ""
	return last
}

// readCertificate returns the certificate in a Secret, encoded in DER, and the hash of the file.
func (r *certificateReloader) readCertificate(ctx context.Context, name types.NamespacedName) (hash string, certificate []byte, err error) {
	found := &corev1.Secret{}
	if err := r.kubernetes.Get(ctx, name, found); err != nil {
		return "", nil, err
	}
	file := found.Data[corev1.TLSCertKey]
	block, _ := pem.Decode(file)
	if block == nil {
		return "", nil, fmt.Errorf("the Secret %s has no certificate in %s", name, corev1.TLSCertKey)
	}
	sum := sha256.Sum256(file)
	return hex.EncodeToString(sum[:]), block.Bytes, nil
}

// reloadAll makes every pod read its certificate again, and looks whether it presents the
// right one then: the kubelet may not have brought the new files to the pod yet. The error
// names the pods that do not.
func (r *certificateReloader) reloadAll(ctx context.Context, resource *foreignapi.Dragonfly, found *objects, certificate []byte) error {
	var failures []error
	labels := map[string]string{labelApp: resource.Name, labelAppName: appNameDragonfly}
	for _, pod := range found.podsWhere(resource.Namespace, hasLabels(labels)) {
		// A pod without an address has yet to start, and will read the present files then.
		if pod.Status.PodIP == "" || !pod.DeletionTimestamp.IsZero() {
			continue
		}
		if err := r.reloadOne(ctx, pod.Status.PodIP, certificate); err != nil {
			failures = append(failures, fmt.Errorf("pod %s: %w", pod.Name, err))
		}
	}
	return errors.Join(failures...)
}

func (r *certificateReloader) reloadOne(ctx context.Context, ip string, certificate []byte) error {
	if err := r.reload(ctx, net.JoinHostPort(ip, strconv.Itoa(naming.PortDragonflyAdmin))); err != nil {
		return err
	}
	presented, err := r.present(ctx, net.JoinHostPort(ip, strconv.Itoa(naming.PortPrimary)))
	if err == nil && !bytes.Equal(presented, certificate) {
		err = errors.New("it still presents another certificate")
	}
	return err
}

// mark records which certificate all pods use. The operator does not replace pods for that.
func (r *certificateReloader) mark(ctx context.Context, resource *foreignapi.Dragonfly, hash string) error {
	change, err := json.Marshal(map[string]any{
		// If there is another instance of that name by now, this fails.
		"metadata": map[string]any{"uid": resource.UID, "annotations": map[string]string{naming.AnnotationTLSReloadedHash: hash}},
	})
	if err != nil {
		return err
	}
	target := &unstructured.Unstructured{}
	target.SetGroupVersionKind(foreignapi.DragonflyGVK)
	target.SetNamespace(resource.Namespace)
	target.SetName(resource.Name)
	return r.kubernetes.Patch(ctx, target, client.RawPatch(types.MergePatchType, change), client.FieldOwner(fieldManager))
}
