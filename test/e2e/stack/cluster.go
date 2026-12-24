package stack

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
)

const (
	toolbox      = "e2e-toolbox"
	toolboxImage = "public.ecr.aws/docker/library/redis:8.12.2-alpine"
)

// Cluster is the kind cluster of the tests.
type Cluster struct {
	// Kube talks to its API server.
	Kube client.Client

	root       string // of the repository
	kubeconfig string // path

	mu        sync.Mutex
	toolboxes map[string]bool // the namespaces that have one
}

func connect(root, kubeconfig string) (*Cluster, error) {
	scheme := runtime.NewScheme()
	if err := errors.Join(clientgoscheme.AddToScheme(scheme), v1alpha1.AddToScheme(scheme)); err != nil {
		return nil, err
	}
	config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	if err != nil {
		return nil, fmt.Errorf("has \"make e2e-up\" been run? %w", err)
	}
	config.QPS, config.Burst = 100, 200 // Many tests look at the same time.
	kube, err := client.New(config, client.Options{Scheme: scheme})
	return &Cluster{Kube: kube, root: root, kubeconfig: kubeconfig, toolboxes: map[string]bool{}}, err
}

// Kubectl runs kubectl and returns its output.
func (c *Cluster) Kubectl(ctx context.Context, arguments ...string) (string, error) {
	return c.run(ctx, "", "kubectl", arguments...)
}

// Apply applies manifests.
func (c *Cluster) Apply(ctx context.Context, manifests string) error {
	_, err := c.run(ctx, manifests, "kubectl", "apply", "--server-side", "--filename", "-")
	return err
}

// Render renders a Helm chart in a directory of the repository. The values are written like for
// --set.
func (c *Cluster) Render(ctx context.Context, chart, release, namespace string, values ...string) (string, error) {
	arguments := []string{"template", release, chart, "--namespace", namespace, "--skip-tests"}
	for _, value := range values {
		arguments = append(arguments, "--set", value)
	}
	return c.Helm(ctx, arguments...)
}

// Helm runs Helm in the root of the repository and returns its output.
func (c *Cluster) Helm(ctx context.Context, arguments ...string) (string, error) {
	return c.run(ctx, "", os.Getenv("HELM"), arguments...)
}

func (c *Cluster) run(ctx context.Context, input, program string, arguments ...string) (string, error) {
	return runProgram(ctx, c.root, []string{"KUBECONFIG=" + c.kubeconfig}, input, program, arguments...)
}

// Shell runs a script in a pod in a namespace, where it can reach what applications there can
// reach. The pod has redis-cli and nc.
func (c *Cluster) Shell(ctx context.Context, namespace, script string) (string, error) {
	if err := c.prepareToolbox(ctx, namespace); err != nil {
		return "", err
	}
	output, err := c.Kubectl(ctx, "exec", "--namespace", namespace, toolbox, "--", "sh", "-c", script)
	return strings.TrimSpace(output), err
}

// CanReach reports whether a pod in a namespace can open a connection.
func (c *Cluster) CanReach(ctx context.Context, namespace, host string, port int) (bool, error) {
	output, err := c.Shell(ctx, namespace, fmt.Sprintf("nc -z -w 3 %s %d && echo yes || echo no", host, port))
	return output == "yes", err
}

func (c *Cluster) prepareToolbox(ctx context.Context, namespace string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.toolboxes[namespace] {
		return nil
	}
	namespaceObject := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}}
	if err := client.IgnoreAlreadyExists(c.Kube.Create(ctx, namespaceObject)); err != nil {
		return err
	}
	// An earlier run may have left one.
	if _, err := c.Kubectl(ctx, "delete", "pod", toolbox, "--namespace", namespace, "--ignore-not-found"); err != nil {
		return err
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: toolbox},
		Spec: corev1.PodSpec{
			Containers:                    []corev1.Container{{Name: "toolbox", Image: toolboxImage, Command: []string{"sleep", "infinity"}}},
			TerminationGracePeriodSeconds: new(int64(0)),
			// Somebody has to clean up after the commands. "sleep" does not, and after some thousand of
			// them no process could start any more.
			ShareProcessNamespace: new(true),
		},
	}
	if err := c.Kube.Create(ctx, pod); err != nil {
		return err
	}
	if _, err := c.Kubectl(ctx, "wait", "--namespace", namespace, "--for=condition=Ready", "pod/"+toolbox, "--timeout=3m"); err != nil {
		return err
	}
	c.toolboxes[namespace] = true
	return nil
}

var forwarding = regexp.MustCompile(`Forwarding from (127\.0\.0\.1:\d+)`)

// Forward makes a port of a pod or a Service, such as "service/orders-haproxy", available on this
// machine until the context ends. It returns the address.
func (c *Cluster) Forward(ctx context.Context, namespace, target string, port int) (string, error) {
	command := exec.CommandContext(ctx, "kubectl", "port-forward", "--namespace", namespace, target, fmt.Sprintf(":%d", port)) //nolint:gosec // The tests say what to run.
	command.Env = append(os.Environ(), "KUBECONFIG="+c.kubeconfig)
	output, err := command.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := command.Start(); err != nil {
		return "", err
	}
	go func() { _ = command.Wait() }() // It ends with the context.
	lines := bufio.NewScanner(output)
	for lines.Scan() {
		if match := forwarding.FindStringSubmatch(lines.Text()); match != nil {
			return match[1], nil
		}
	}
	return "", fmt.Errorf("forward port %d of %s", port, target)
}

// Certificate returns the certificate with which a port answers. It has to be valid for the host
// and signed by the authority.
func (c *Cluster) Certificate(ctx context.Context, namespace, target string, port int, host, authority string) (*x509.Certificate, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	address, err := c.Forward(ctx, namespace, target, port)
	if err != nil {
		return nil, err
	}
	trusted := x509.NewCertPool()
	if !trusted.AppendCertsFromPEM([]byte(authority)) {
		return nil, errors.New("the authority is not a certificate")
	}
	dialer := &tls.Dialer{Config: &tls.Config{ServerName: host, RootCAs: trusted, MinVersion: tls.VersionTLS12}}
	connection, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	defer func() { _ = connection.Close() }()
	secured, isTLS := connection.(*tls.Conn)
	if !isTLS {
		return nil, errors.New("the connection is not encrypted")
	}
	return secured.ConnectionState().PeerCertificates[0], nil
}

// IsGone returns an error as long as there is an object.
func (c *Cluster) IsGone(ctx context.Context, object client.Object, namespace, name string) error {
	err := c.Kube.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, object)
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("there still is %s", name)
}
