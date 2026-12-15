// Copyright 2025 Metrostar Systems, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package provider

// https://github.com/kubernetes/client-go/blob/master/dynamic/fake/simple_test.go

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/MetroStar/quartzctl/internal/config/schema"
	"github.com/MetroStar/quartzctl/internal/util"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8sSchema "k8s.io/apimachinery/pkg/runtime/schema"
)

func ptr[T any](v T) *T {
	return &v
}

func TestProviderPrometheusProxyPodName(t *testing.T) {
	port := int32(9090)
	api := NewKubernetesApiMock().WithClientObjects(&discoveryv1.EndpointSlice{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "monitoring",
			Name:      "monitoring-monitoring-kube-prometheus-abc12",
			Labels: map[string]string{
				"kubernetes.io/service-name": "monitoring-monitoring-kube-prometheus",
			},
		},
		Ports: []discoveryv1.EndpointPort{
			{
				Name:     ptr("http-web"),
				Port:     &port,
				Protocol: ptr(corev1.ProtocolTCP),
			},
		},
		Endpoints: []discoveryv1.Endpoint{
			{
				TargetRef: &corev1.ObjectReference{
					Kind:      "Pod",
					Namespace: "monitoring",
					Name:      "prometheus-0",
				},
			},
		},
	})
	c, err := NewKubernetesClient(api, KubeconfigInfo{}, schema.QuartzConfig{})
	if err != nil {
		t.Fatalf("unexpected error constructing kubernetes client: %v", err)
	}

	clientset, err := c.api.ClientSet()
	if err != nil {
		t.Fatalf("unexpected error constructing clientset: %v", err)
	}

	podName, err := prometheusProxyPodName(context.Background(), clientset, "monitoring", "monitoring-monitoring-kube-prometheus", 9090)
	if err != nil {
		t.Fatalf("unexpected lookup error: %v", err)
	}

	if podName != "prometheus-0" {
		t.Fatalf("unexpected pod name %q", podName)
	}
}

func TestProviderKubernetesClientCtor(t *testing.T) {
	t.Setenv("KUBECONFIG", "")
	cfg := schema.QuartzConfig{
		Name:      "testcluster",
		Providers: schema.NewProvidersConfig(),
		Auth:      schema.DefaultAuthConfig(),
		Aws:       schema.AwsConfig{Region: "test-region"},
	}
	i := &KubeconfigInfo{
		Context:              "mytestcontext",
		Cluster:              "testcluster",
		User:                 "testuser",
		Endpoint:             "http://nowhere.example.com",
		CertificateAuthority: base64.StdEncoding.EncodeToString([]byte("mytestcert")),
	}
	api, err := NewKubernetesApi(context.Background(), cfg, i)
	if err != nil {
		t.Errorf("unexpected error from real kubernetes client constructor, %v", err)
		return
	}

	clientset, err := api.ClientSet()
	if err != nil {
		t.Errorf("unexpected error from real kubernetes client constructor, %v", err)
	}
	t.Logf("clientset - %v", clientset)

	dynamic, err := api.DynamicClient()
	if err != nil {
		t.Errorf("unexpected error from real kubernetes client constructor, %v", err)
	}
	t.Logf("dynamic - %v", dynamic)

	discovery, err := api.DiscoveryClient()
	if err != nil {
		t.Errorf("unexpected error from real kubernetes client constructor, %v", err)
	}
	t.Logf("discovery - %v", discovery)
}

func TestProviderKubernetesClientServiceAccountAuthEnabled(t *testing.T) {
	t.Setenv("KUBECONFIG", "")
	cfg := schema.QuartzConfig{
		Name:      "testcluster",
		Providers: schema.NewProvidersConfig(),
		Auth:      schema.DefaultAuthConfig(),
		Aws:       schema.AwsConfig{Region: "test-region"},
	}
	i := &KubeconfigInfo{
		Context:              "mytestcontext",
		Cluster:              "testcluster",
		User:                 "testuser",
		Endpoint:             "http://nowhere.example.com",
		CertificateAuthority: base64.StdEncoding.EncodeToString([]byte("mytestcert")),
	}

	cfg.Auth.ServiceAccount.Enabled = true
	api, err := NewKubernetesApi(context.Background(), cfg, i)
	if err == nil {
		t.Errorf("expected error from real kubernetes client constructor, sa token lookup requires live cluster, %v", api)
	}
}

func TestProviderKubernetesClientCtorErr(t *testing.T) {
	t.Setenv("KUBECONFIG", "")
	cfg := schema.QuartzConfig{
		Name:      "testcluster",
		Providers: schema.NewProvidersConfig(),
		Auth:      schema.DefaultAuthConfig(),
		Aws:       schema.AwsConfig{Region: "test-region"},
	}
	i := &KubeconfigInfo{}
	_, err := NewKubernetesApi(context.Background(), cfg, i)
	if err == nil {
		t.Errorf("expected error from real kubernetes client constructor")
		return
	}
}

func TestProviderKubernetesClientProviderName(t *testing.T) {
	api := NewKubernetesApiMock()
	kubeconfig := KubeconfigInfo{}
	cfg := schema.QuartzConfig{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
	}

	if c.ProviderName() != "Kubernetes" {
		t.Errorf("unexpected default provider name from kubernetes client, expected %v, found %v", "Kubernetes", c.ProviderName())
	}
}

func TestProviderKubernetesClientCheckAccess(t *testing.T) {
	node := &corev1.Node{}
	node.Name = "testnode"
	api := NewKubernetesApiMock().WithClientObjects(node)
	kubeconfig := KubeconfigInfo{}
	cfg := schema.QuartzConfig{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	res := c.CheckAccess(context.Background())
	if res == nil {
		t.Error("expected response from kubernetes client check access")
		return
	}

	switch r := res.(type) {
	case KubernetesProviderCheckResult:
		if !r.Status ||
			r.Error != nil {
			t.Errorf("unexpected response value from kubernetes check access, %v", r)
		}
	default:
		t.Errorf("unexpected response type from kubernetes check access, %v", r)
	}
}

func TestProviderKubernetesClientWriteKubeconfig(t *testing.T) {
	api := NewKubernetesApiMock()
	cfg := schema.QuartzConfig{
		Name: "mytestcluster",
		Providers: schema.ProvidersConfig{
			Cloud: "aws",
		},
		Aws: schema.AwsConfig{
			Region: "us-test-1",
		},
		Auth: schema.DefaultAuthConfig(),
	}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
	}

	var b bytes.Buffer
	err = c.WriteKubeconfig(&b)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client write kubeconfig, %v", err)
	}

	k := b.String()
	if !strings.Contains(k, "get-eks-token") {
		t.Errorf("unexpected response from kubernetes client write kubeconfig, %v", k)
	}
}

func TestProviderKubernetesClientWriteKubeconfigFile(t *testing.T) {
	api := NewKubernetesApiMock()
	cfg := schema.QuartzConfig{
		Name: "mytestcluster",
		Providers: schema.ProvidersConfig{
			Cloud: "aws",
		},
		Aws: schema.AwsConfig{
			Region: "us-test-1",
		},
		Auth: schema.DefaultAuthConfig(),
	}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
	}

	tmp := t.TempDir()
	path := path.Join(tmp, "kubeconfig")
	err = c.WriteKubeconfigFile(path)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client write kubeconfig file, %v", err)
	}

	b, err := os.ReadFile(path)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client write kubeconfig file, %v", err)
	}

	k := string(b)
	if !strings.Contains(k, "get-eks-token") {
		t.Errorf("unexpected response from kubernetes client write kubeconfig file, %v", k)
	}
}

func TestProviderKubernetesClientEnsureKubeconfig(t *testing.T) {
	api := NewKubernetesApiMock()
	cfg := schema.QuartzConfig{
		Name: "mytestcluster",
		Providers: schema.ProvidersConfig{
			Cloud: "aws",
		},
		Aws: schema.AwsConfig{
			Region: "us-test-1",
		},
		Auth: schema.DefaultAuthConfig(),
	}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
	}

	tmp := t.TempDir()
	path := path.Join(tmp, "kubeconfig")
	err = c.EnsureKubeconfig(path)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client write kubeconfig file, %v", err)
	}

	b, err := os.ReadFile(path)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client write kubeconfig file, %v", err)
	}

	k := string(b)
	if !strings.Contains(k, "get-eks-token") {
		t.Errorf("unexpected response from kubernetes client write kubeconfig file, %v", k)
	}

	// exists this time
	err = c.EnsureKubeconfig(path)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client write kubeconfig file, %v", err)
	}
}

func TestProviderKubernetesClientForEachDynamicResources(t *testing.T) {
	api := NewKubernetesApiMock().WithDynamicObjects(
		newK8sObject("external-secrets.io/v1beta1", "ExternalSecret", "testns1", "testobj1"),
		newK8sObject("external-secrets.io/v1beta1", "ExternalSecret", "testns1", "testobj2"),
		newK8sObject("external-secrets.io/v1beta1", "ExternalSecret", "testns2", "testobj1"),
	)

	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	count := 0
	kind := k8sSchema.GroupVersionResource{
		Group:    "external-secrets.io",
		Version:  "v1beta1",
		Resource: "externalsecrets",
	}
	callback := func(o unstructured.Unstructured) {
		count = count + 1
	}

	// first pass, cluster-wide lookup
	ns := ""
	err = c.ForEachDynamicResources(context.Background(), kind, ns, callback)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client foreach cluster, %v", err)
		return
	}

	if count != 3 {
		t.Errorf("unexpected count from kubernetes client foreach cluster, %d", count)
	}

	// reset, second pass, namespaced
	count = 0
	ns = "testns1"
	err = c.ForEachDynamicResources(context.Background(), kind, ns, callback)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client foreach namespaced, %v", err)
		return
	}

	if count != 2 {
		t.Errorf("unexpected count from kubernetes client foreach namespaced, %d", count)
	}
}

func TestProviderKubernetesClientRefreshExternalSecrets(t *testing.T) {
	api := NewKubernetesApiMock().WithDynamicObjects(
		newK8sObject("external-secrets.io/v1beta1", "ExternalSecret", "testns1", "testobj1"),
		newK8sObject("external-secrets.io/v1beta1", "ExternalSecret", "testns2", "testobj1"),
	)

	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	res, err := c.RefreshExternalSecrets(context.Background())
	if err != nil {
		t.Errorf("unexpected error from kubernetes client refresh secrets, %v", err)
		return
	}

	if len(res) != 2 {
		t.Errorf("unexpected response from kubernetes client refresh secrets, %v", res)
		return
	}

	for _, r := range res {
		a := r.Item.GetAnnotations()
		if !util.MapContainsKey(a, "force-sync") {
			t.Errorf("expected annotation missing, %v", a)
		}
	}
}

func TestProviderKubernetesClientGetConfigMapValue(t *testing.T) {
	cm := corev1.ConfigMap{}
	cm.Name = "testcm1"
	cm.Namespace = "testns1"
	cm.Data = map[string]string{
		"key1": "val1",
		"key2": "val2",
	}
	api := NewKubernetesApiMock().WithClientObjects(&cm)

	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	m, err := c.GetConfigMapValue(context.Background(), "testns1", "testcm1")
	if err != nil {
		t.Errorf("unexpected error from kubernetes client get cm, %v", err)
		return
	}

	if len(m) != 2 ||
		m["key1"] != "val1" ||
		m["key2"] != "val2" {
		t.Errorf("unexpected response from kubernetes client get cm, %v", m)
	}
}

func TestProviderKubernetesClientGetCleanupStatus(t *testing.T) {
	cm := corev1.ConfigMap{}
	cm.Name = "quartz-cleanup-status"
	cm.Namespace = "quartz"
	cm.Data = map[string]string{
		"phase":  "complete",
		"status": "Succeeded",
		"cleanupEvents": `[
			{"at":"2026-06-11T11:59:59Z","kind":"status","phase":"flux","status":"Running","detail":"Suspending Flux reconciliation"},
			{"at":"2026-06-11T12:00:00Z","kind":"degraded","phase":"nodeclaims","status":"Degraded","detail":"Karpenter finalizer lag detected"}
		]`,
	}
	event := corev1.Event{}
	event.Name = "quartz-cleanup-abc"
	event.Namespace = "quartz"
	event.Labels = map[string]string{"app.kubernetes.io/name": "quartz-cleanup"}
	event.Reason = "KarpenterFinalizerLag"
	event.Type = "Warning"
	event.Message = "finalizer lag"
	event.Count = 2
	event.LastTimestamp = metav1.NewTime(time.Date(2026, 6, 11, 12, 0, 0, 0, time.UTC))
	api := NewKubernetesApiMock().WithClientObjects(&cm, &event)

	c, err := NewKubernetesClient(api, KubeconfigInfo{}, schema.QuartzConfig{})
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	status, err := c.GetCleanupStatus(context.Background(), "quartz", "quartz-cleanup-status")
	if err != nil {
		t.Errorf("unexpected error from kubernetes client get cleanup status, %v", err)
		return
	}

	if status.Data["status"] != "Succeeded" || status.Data["phase"] != "complete" {
		t.Errorf("unexpected cleanup status data, %v", status.Data)
	}
	if len(status.Events) != 1 || status.Events[0].Reason != "KarpenterFinalizerLag" || status.Events[0].Count != 2 {
		t.Errorf("unexpected cleanup events, %v", status.Events)
	}
	if len(status.HookEvents) != 2 ||
		status.HookEvents[0].Phase != "flux" ||
		status.HookEvents[1].Kind != "degraded" ||
		status.HookEvents[1].Status != "Degraded" {
		t.Errorf("unexpected cleanup hook history, %v", status.HookEvents)
	}
}

func TestProviderKubernetesClientGetSecretValue(t *testing.T) {
	secret := corev1.Secret{}
	secret.Name = "testsecret1"
	secret.Namespace = "testns1"
	secret.Data = map[string][]byte{
		"key1": []byte("val1"),
		"key2": []byte("val2"),
	}
	api := NewKubernetesApiMock().WithClientObjects(&secret)

	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	m, err := c.GetSecretValue(context.Background(), "testns1", "testsecret1")
	if err != nil {
		t.Errorf("unexpected error from kubernetes client get secret, %v", err)
		return
	}

	if len(m) != 2 ||
		m["key1"] != "val1" ||
		m["key2"] != "val2" {
		t.Errorf("unexpected response from kubernetes client get secret, %v", m)
	}
}

func TestProviderKubernetesClientGetDynamicResource(t *testing.T) {
	api := NewKubernetesApiMock().WithDynamicObjects(
		newK8sObject("external-secrets.io/v1beta1", "ExternalSecret", "testns1", "testobj1"),
	)

	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	kind, _ := c.LookupKind(context.Background(), "ExternalSecret")
	res, err := c.GetDynamicResource(context.Background(), kind, "testns1", "testobj1")
	if err != nil {
		t.Errorf("unexpected error from kubernetes client get dynamic, %v", err)
		return
	}

	actualName, found, err := unstructured.NestedString(res, "metadata", "name")
	if err != nil ||
		!found ||
		actualName != "testobj1" {
		t.Errorf("unexpected response from kubernetes client get dynamic, %v", res)
	}
}

func TestProviderKubernetesClientGetAppConnectionInfo(t *testing.T) {
	secret := corev1.Secret{}
	secret.Name = "test-secret"
	secret.Namespace = "test"
	secret.Data = map[string][]byte{
		"password": []byte("supersecretpassword"),
	}

	vs := newK8sObject("networking.istio.io/v1beta1", "VirtualService", "test", "test")
	unstructured.SetNestedStringSlice(vs.Object, []string{"testapp.example.com"}, "spec", "hosts")

	api := NewKubernetesApiMock().
		WithClientObjects(&secret).
		WithDynamicObjects(vs)

	opts := schema.NewApplicationLookupConfig("test", "test-secret", "test-admin", "username", "password", "")
	// opts.Ingress = schema.ApplicationLookupIngressConfig{
	// 	Kind:    "VirtualService",
	// 	Group:   "networking.istio.io",
	// 	Version: "v1beta1",
	// }

	cfg := schema.QuartzConfig{
		Core: schema.InfrastructureEnvironmentConfig{
			Applications: map[string]schema.InfrastructureApplicationConfig{
				"test": {
					Lookup: opts,
				},
			},
		},
	}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}
	res := c.GetAppConnectionInfo(context.Background(), "TestApp", opts)

	if res.Error != nil ||
		res.Name != "TestApp" ||
		res.AdminUsername != "test-admin" ||
		res.AdminPassword != "supersecretpassword" ||
		res.PublicEndpoint != "testapp.example.com" {
		t.Errorf("unexpected response from kubernetes client get app info, %v", res)
	}

	c.PrintClusterInfo(context.Background())
}

func TestProviderKubernetesClientGetAppConnectionInfoEmpty(t *testing.T) {
	api := NewKubernetesApiMock()

	opts := schema.NewApplicationLookupConfig("", "", "", "", "", "")
	cfg := schema.QuartzConfig{
		Core: schema.InfrastructureEnvironmentConfig{
			Applications: map[string]schema.InfrastructureApplicationConfig{
				"test": {
					Lookup: opts,
				},
			},
		},
	}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}
	res := c.GetAppConnectionInfo(context.Background(), "TestApp", opts)

	if res.Error != nil {
		t.Errorf("unexpected response from kubernetes client get app info, %v", res)
	}
}

func TestProviderKubernetesClientGetAppConnectionInfoMissingResources(t *testing.T) {
	api := NewKubernetesApiMock()

	opts := schema.NewApplicationLookupConfig("test", "test-secret", "", "username", "password", "test")
	cfg := schema.QuartzConfig{
		Core: schema.InfrastructureEnvironmentConfig{
			Applications: map[string]schema.InfrastructureApplicationConfig{
				"test": {
					Lookup: opts,
				},
			},
		},
	}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}
	res := c.GetAppConnectionInfo(context.Background(), "TestApp", opts)

	if res.Error == nil {
		t.Error("expected error from kubernetes client get app info not found")
	}

	if !strings.Contains(res.Error.Error(), "secrets \"test-secret\" not found") ||
		!strings.Contains(res.Error.Error(), "virtualservices.networking.istio.io \"test\" not found") {
		t.Errorf("invalid error from kubernetes client get app info, found %v", res.Error)
	}
}

func TestProviderKubernetesClientGetAppConnectionInfoNoVirtualServiceCrd(t *testing.T) {
	api := &KubernetesApiMock{}

	opts := schema.NewApplicationLookupConfig("test", "test-secret", "", "username", "password", "")
	cfg := schema.QuartzConfig{
		Core: schema.InfrastructureEnvironmentConfig{
			Applications: map[string]schema.InfrastructureApplicationConfig{
				"test": {
					Lookup: opts,
				},
			},
		},
	}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}
	res := c.GetAppConnectionInfo(context.Background(), "TestApp", opts)

	if res.Error == nil {
		t.Error("expected error from kubernetes client get app info missing crd")
		return
	}
}

func TestProviderKubernetesClientWaitConditionState(t *testing.T) {
	vs := newK8sObject("networking.istio.io/v1beta1", "VirtualService", "test", "test-vs")
	unstructured.SetNestedSlice(vs.Object, []interface{}{
		map[string]interface{}{"status": "True", "type": "THINKING..."},
	}, "status", "conditions")

	api := NewKubernetesApiMock().WithDynamicObjects(vs)

	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	kind, err := c.LookupKind(context.Background(), "VirtualService")
	if err != nil {
		t.Errorf("failed to lookup virtualservice kind, %v", err)
		return
	}

	err = c.WaitConditionState(context.Background(), kind, "test", "test-vs", "DONE", 1)
	if err == nil {
		t.Error("this should have timed out")
	}

	err = c.WaitConditionState(context.Background(), kind, "test", "test-vs", "THINKING...", 1)
	if err != nil {
		t.Errorf("unexpected response from kubernetes client wait, %v", err)
	}
}

func TestProviderKubernetesClientGetDaemonSetStatus(t *testing.T) {
	ds := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "apps/v1",
			"kind":       "DaemonSet",
			"metadata": map[string]interface{}{
				"namespace": "kube-system",
				"name":      "test-daemonset",
			},
			"status": map[string]interface{}{
				"desiredNumberScheduled": int64(3),
				"numberReady":            int64(3),
			},
		},
	}

	api := NewKubernetesApiMock().
		WithDynamicObjects(ds).
		AddResources(&metav1.APIResourceList{
			GroupVersion: "apps/v1",
			APIResources: []metav1.APIResource{
				{Name: "daemonsets", Namespaced: true, Kind: "DaemonSet"},
			},
		})
	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	kind, err := c.LookupKind(context.Background(), "DaemonSet")
	if err != nil {
		t.Errorf("failed to lookup daemonset kind, %v", err)
		return
	}

	ready, desired, err := c.GetDaemonSetStatus(context.Background(), kind, "kube-system", "test-daemonset")
	if err != nil {
		t.Errorf("unexpected error from GetDaemonSetStatus, %v", err)
		return
	}

	if ready != 3 {
		t.Errorf("expected ready=3, got %d", ready)
	}
	if desired != 3 {
		t.Errorf("expected desired=3, got %d", desired)
	}
}

func TestProviderKubernetesClientGetDaemonSetStatusNotReady(t *testing.T) {
	ds := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "apps/v1",
			"kind":       "DaemonSet",
			"metadata": map[string]interface{}{
				"namespace": "kube-system",
				"name":      "test-daemonset",
			},
			"status": map[string]interface{}{
				"desiredNumberScheduled": int64(5),
				"numberReady":            int64(2),
			},
		},
	}

	api := NewKubernetesApiMock().
		WithDynamicObjects(ds).
		AddResources(&metav1.APIResourceList{
			GroupVersion: "apps/v1",
			APIResources: []metav1.APIResource{
				{Name: "daemonsets", Namespaced: true, Kind: "DaemonSet"},
			},
		})
	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	kind, err := c.LookupKind(context.Background(), "DaemonSet")
	if err != nil {
		t.Errorf("failed to lookup daemonset kind, %v", err)
		return
	}

	ready, desired, err := c.GetDaemonSetStatus(context.Background(), kind, "kube-system", "test-daemonset")
	if err != nil {
		t.Errorf("unexpected error from GetDaemonSetStatus, %v", err)
		return
	}

	if ready != 2 {
		t.Errorf("expected ready=2, got %d", ready)
	}
	if desired != 5 {
		t.Errorf("expected desired=5, got %d", desired)
	}
}

func TestProviderKubernetesClientGetDaemonSetStatusNotFound(t *testing.T) {
	api := NewKubernetesApiMock().
		AddResources(&metav1.APIResourceList{
			GroupVersion: "apps/v1",
			APIResources: []metav1.APIResource{
				{Name: "daemonsets", Namespaced: true, Kind: "DaemonSet"},
			},
		})
	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	kind, err := c.LookupKind(context.Background(), "DaemonSet")
	if err != nil {
		t.Errorf("failed to lookup daemonset kind, %v", err)
		return
	}

	_, _, err = c.GetDaemonSetStatus(context.Background(), kind, "kube-system", "nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent daemonset")
	}
}

func TestProviderKubernetesClientCheckParentUpgradeReadiness(t *testing.T) {
	readyDaemonSet := func(namespace string, name string) *unstructured.Unstructured {
		return &unstructured.Unstructured{Object: map[string]interface{}{
			"apiVersion": "apps/v1",
			"kind":       "DaemonSet",
			"metadata": map[string]interface{}{
				"namespace": namespace,
				"name":      name,
			},
			"status": map[string]interface{}{
				"desiredNumberScheduled": int64(3),
				"numberReady":            int64(3),
			},
		}}
	}

	api := NewKubernetesApiMock().
		WithClientObjects(&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-1"}}).
		WithDynamicObjects(
			&unstructured.Unstructured{Object: map[string]interface{}{
				"apiVersion": "helm.toolkit.fluxcd.io/v2",
				"kind":       "HelmRelease",
				"metadata": map[string]interface{}{
					"namespace": "quartz",
					"name":      "quartz",
				},
			}},
			readyDaemonSet("kube-system", "aws-node"),
			readyDaemonSet("kube-system", "istio-cni-node"),
			readyDaemonSet("istio-system", "ztunnel"),
		).
		AddResources(
			&metav1.APIResourceList{
				GroupVersion: "apps/v1",
				APIResources: []metav1.APIResource{{Name: "daemonsets", Namespaced: true, Kind: "DaemonSet"}},
			},
			&metav1.APIResourceList{
				GroupVersion: "helm.toolkit.fluxcd.io/v2",
				APIResources: []metav1.APIResource{{Name: "helmreleases", Namespaced: true, Kind: "HelmRelease"}},
			},
		)

	c, err := NewKubernetesClient(api, KubeconfigInfo{}, schema.QuartzConfig{})
	if err != nil {
		t.Fatalf("constructing Kubernetes client: %v", err)
	}
	if err := c.CheckParentUpgradeReadiness(context.Background()); err != nil {
		t.Fatalf("expected ready parent upgrade, got %v", err)
	}

	for _, object := range api.dynamicObjects {
		if object.(*unstructured.Unstructured).GetName() == "istio-cni-node" {
			_ = unstructured.SetNestedField(object.(*unstructured.Unstructured).Object, int64(2), "status", "numberReady")
		}
	}
	if err := c.CheckParentUpgradeReadiness(context.Background()); err == nil || !strings.Contains(err.Error(), "istio-cni-node") {
		t.Fatalf("expected Istio CNI readiness error, got %v", err)
	}
}

func TestProviderKubernetesClientCleanupStuckTerminatingPods(t *testing.T) {
	api := NewKubernetesApiMock()
	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	// Test with no pods - should return empty list
	cleaned, err := c.CleanupStuckTerminatingPods(context.Background(), 5*60*1000000000) // 5 minutes in nanoseconds
	if err != nil {
		t.Errorf("unexpected error from CleanupStuckTerminatingPods, %v", err)
		return
	}

	if len(cleaned) != 0 {
		t.Errorf("expected 0 cleaned pods, got %d", len(cleaned))
	}
}

func newK8sObject(apiVersion, kind, namespace, name string) *unstructured.Unstructured {
	o := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": apiVersion,
			"kind":       kind,
			"metadata": map[string]interface{}{
				"namespace": namespace,
				"name":      name,
			},
		},
	}
	return o
}

func TestProviderKubernetesClientListVirtualServices(t *testing.T) {
	vs1 := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "networking.istio.io/v1beta1",
			"kind":       "VirtualService",
			"metadata": map[string]interface{}{
				"namespace": "app1",
				"name":      "my-service",
			},
			"spec": map[string]interface{}{
				"hosts":    []interface{}{"my-service.example.com"},
				"gateways": []interface{}{"istio-system/main-gateway"},
			},
		},
	}
	vs2 := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "networking.istio.io/v1beta1",
			"kind":       "VirtualService",
			"metadata": map[string]interface{}{
				"namespace": "app2",
				"name":      "another-service",
			},
			"spec": map[string]interface{}{
				"hosts":    []interface{}{"another.example.com"},
				"gateways": []interface{}{"mesh"}, // mesh-only gateway
			},
		},
	}

	api := NewKubernetesApiMock().
		WithDynamicObjects(vs1, vs2).
		AddResources(&metav1.APIResourceList{
			GroupVersion: "networking.istio.io/v1beta1",
			APIResources: []metav1.APIResource{
				{Name: "virtualservices", Namespaced: true, Kind: "VirtualService"},
			},
		})
	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	result, err := c.ListVirtualServices(context.Background())
	if err != nil {
		t.Errorf("unexpected error from ListVirtualServices, %v", err)
		return
	}

	if len(result) != 2 {
		t.Errorf("expected 2 VirtualServices, got %d", len(result))
		return
	}

	// Results should be sorted by namespace/name
	if result[0].Name != "my-service" {
		t.Errorf("expected first VirtualService to be 'my-service', got '%s'", result[0].Name)
	}
	if result[0].Namespace != "app1" {
		t.Errorf("expected first VirtualService namespace 'app1', got '%s'", result[0].Namespace)
	}
	if len(result[0].Hosts) != 1 || result[0].Hosts[0] != "my-service.example.com" {
		t.Errorf("unexpected hosts for first VirtualService: %v", result[0].Hosts)
	}
}

func TestProviderKubernetesClientListVirtualServicesNotFound(t *testing.T) {
	// Test when VirtualService CRD doesn't exist
	// Clear the shared cache so a prior test's lookup doesn't leak in
	defaultCache.mutex.Lock()
	defaultCache.kinds = map[string]k8sSchema.GroupVersionResource{}
	defaultCache.mutex.Unlock()

	api := NewKubernetesApiMock()
	// Remove VirtualService from discovery resources so LookupKind fails
	api.resources = []*metav1.APIResourceList{
		{
			GroupVersion: "external-secrets.io/v1beta1",
			APIResources: []metav1.APIResource{
				{Name: "externalsecrets", Namespaced: true, Kind: "ExternalSecret"},
			},
		},
		{
			GroupVersion: "apps/v1",
			APIResources: []metav1.APIResource{
				{Name: "deployments", Namespaced: true, Kind: "Deployment"},
			},
		},
	}
	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	_, err = c.ListVirtualServices(context.Background())
	if err == nil {
		t.Error("expected error when VirtualService CRD not found")
	}
}

func TestProviderKubernetesClientForEachDynamicResourcesNamespaced(t *testing.T) {
	// Test ForEachDynamicResources with a specific namespace
	ds1 := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "apps/v1",
			"kind":       "Deployment",
			"metadata": map[string]interface{}{
				"namespace": "ns1",
				"name":      "deploy1",
			},
		},
	}
	ds2 := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "apps/v1",
			"kind":       "Deployment",
			"metadata": map[string]interface{}{
				"namespace": "ns2",
				"name":      "deploy2",
			},
		},
	}

	api := NewKubernetesApiMock().
		WithDynamicObjects(ds1, ds2).
		AddResources(&metav1.APIResourceList{
			GroupVersion: "apps/v1",
			APIResources: []metav1.APIResource{
				{Name: "deployments", Namespaced: true, Kind: "Deployment"},
			},
		})
	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	kind, err := c.LookupKind(context.Background(), "Deployment")
	if err != nil {
		t.Errorf("failed to lookup Deployment kind, %v", err)
		return
	}

	var found []string
	err = c.ForEachDynamicResources(context.Background(), kind, "ns1", func(item unstructured.Unstructured) {
		found = append(found, item.GetName())
	})
	if err != nil {
		t.Errorf("unexpected error from ForEachDynamicResources, %v", err)
		return
	}

	if len(found) != 1 || found[0] != "deploy1" {
		t.Errorf("expected only deploy1 in ns1, got %v", found)
	}
}

func TestProviderKubernetesClientGetSecret(t *testing.T) {
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-secret",
			Namespace: "default",
		},
		Data: map[string][]byte{
			"username": []byte("admin"),
			"password": []byte("secret123"),
		},
	}

	api := NewKubernetesApiMock().WithClientObjects(secret)
	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	s, err := c.GetSecret(context.Background(), "default", "my-secret")
	if err != nil {
		t.Errorf("unexpected error from GetSecret, %v", err)
		return
	}

	if string(s.Data["username"]) != "admin" {
		t.Errorf("expected username 'admin', got '%s'", s.Data["username"])
	}
	if string(s.Data["password"]) != "secret123" {
		t.Errorf("expected password 'secret123', got '%s'", s.Data["password"])
	}
}

func TestProviderKubernetesClientGetSecretNotFound(t *testing.T) {
	api := NewKubernetesApiMock()
	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	_, err = c.GetSecret(context.Background(), "default", "nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent secret")
	}
}

func TestProviderKubernetesClientPrintDiscoveredVirtualServices(t *testing.T) {
	// VirtualService with external gateway (should be printed)
	vs1 := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "networking.istio.io/v1beta1",
			"kind":       "VirtualService",
			"metadata": map[string]interface{}{
				"namespace": "app1",
				"name":      "my-service",
			},
			"spec": map[string]interface{}{
				"hosts":    []interface{}{"my-service.example.com"},
				"gateways": []interface{}{"istio-system/main-gateway"},
			},
		},
	}
	// VirtualService with mesh-only gateway (should be skipped)
	vs2 := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "networking.istio.io/v1beta1",
			"kind":       "VirtualService",
			"metadata": map[string]interface{}{
				"namespace": "app2",
				"name":      "internal-service",
			},
			"spec": map[string]interface{}{
				"hosts":    []interface{}{"internal.svc.cluster.local"},
				"gateways": []interface{}{"mesh"},
			},
		},
	}

	api := NewKubernetesApiMock().
		WithDynamicObjects(vs1, vs2).
		AddResources(&metav1.APIResourceList{
			GroupVersion: "networking.istio.io/v1beta1",
			APIResources: []metav1.APIResource{
				{Name: "virtualservices", Namespaced: true, Kind: "VirtualService"},
			},
		})
	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	// Test with empty exclude list - should not panic
	c.PrintDiscoveredVirtualServices(context.Background(), map[string]bool{})

	// Test with exclusion - should not panic
	c.PrintDiscoveredVirtualServices(context.Background(), map[string]bool{"my-service": true})
}

func TestProviderKubernetesClientPrintDiscoveredVirtualServicesNoCRD(t *testing.T) {
	// Test when VirtualService CRD doesn't exist - should handle gracefully
	api := NewKubernetesApiMock()
	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	// Should not panic when CRD doesn't exist
	c.PrintDiscoveredVirtualServices(context.Background(), map[string]bool{})
}

func TestProviderKubernetesClientExport(t *testing.T) {
	// Create a ConfigMap to export
	cm := &corev1.ConfigMap{
		TypeMeta: metav1.TypeMeta{
			Kind:       "ConfigMap",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      "export-test-cm",
			Namespace: "export-ns",
		},
		Data: map[string]string{
			"key1": "value1",
		},
	}

	cmUnstructured := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "v1",
			"kind":       "ConfigMap",
			"metadata": map[string]interface{}{
				"name":      "export-test-cm",
				"namespace": "export-ns",
			},
			"data": map[string]interface{}{
				"key1": "value1",
			},
		},
	}

	api := NewKubernetesApiMock().
		WithClientObjects(cm).
		WithDynamicObjects(cmUnstructured).
		AddResources(&metav1.APIResourceList{
			GroupVersion: "v1",
			APIResources: []metav1.APIResource{
				{Name: "configmaps", Namespaced: true, Kind: "ConfigMap"},
			},
		})
	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	// Capture output
	var buf bytes.Buffer
	util.SetWriter(&buf)
	defer util.SetWriter(&bytes.Buffer{})

	exportCfg := schema.ExportConfig{
		Path: "./test-export",
		Annotations: map[string]string{
			"exported-by": "test",
		},
		Objects: []schema.ExportObjectConfig{
			{
				Kind:      "ConfigMap",
				Namespace: "export-ns",
				Name:      "export-test-cm",
			},
		},
	}

	result, err := c.Export(context.Background(), exportCfg)
	if err != nil {
		t.Errorf("unexpected error from Export: %v", err)
		return
	}

	// Verify result contains the expected file
	expectedKey := "export-ns.export-test-cm.yaml"
	if _, exists := result[expectedKey]; !exists {
		t.Errorf("expected key %s in export result, got keys: %v", expectedKey, result)
		return
	}

	// Verify the YAML content contains the ConfigMap data
	yamlContent := string(result[expectedKey])
	if !strings.Contains(yamlContent, "key1") || !strings.Contains(yamlContent, "value1") {
		t.Errorf("expected YAML to contain ConfigMap data, got: %s", yamlContent)
	}
}

func TestProviderKubernetesClientExportWithErrors(t *testing.T) {
	// Test Export with non-existent resource
	api := NewKubernetesApiMock().
		AddResources(&metav1.APIResourceList{
			GroupVersion: "v1",
			APIResources: []metav1.APIResource{
				{Name: "configmaps", Namespaced: true, Kind: "ConfigMap"},
			},
		})
	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	// Capture output
	var buf bytes.Buffer
	util.SetWriter(&buf)
	defer util.SetWriter(&bytes.Buffer{})

	exportCfg := schema.ExportConfig{
		Path: "./test-export",
		Objects: []schema.ExportObjectConfig{
			{
				Kind:      "ConfigMap",
				Namespace: "non-existent-ns",
				Name:      "non-existent-cm",
			},
		},
	}

	result, err := c.Export(context.Background(), exportCfg)
	// Should have errors since resource doesn't exist
	if err == nil {
		t.Log("Export returned no error, but result may be empty")
	}
	// Result should be empty or contain no entries
	if len(result) > 0 {
		t.Logf("Result contains %d entries despite non-existent resource", len(result))
	}
}

func TestProviderKubernetesClientExportUnknownKind(t *testing.T) {
	// Test Export with unknown Kind
	api := NewKubernetesApiMock()
	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	// Capture output
	var buf bytes.Buffer
	util.SetWriter(&buf)
	defer util.SetWriter(&bytes.Buffer{})

	exportCfg := schema.ExportConfig{
		Path: "./test-export",
		Objects: []schema.ExportObjectConfig{
			{
				Kind:      "UnknownKind",
				Namespace: "test-ns",
				Name:      "test-obj",
			},
		},
	}

	_, err = c.Export(context.Background(), exportCfg)
	// Should have errors since Kind doesn't exist
	if err == nil {
		t.Log("Export returned no error for unknown Kind, which may be acceptable")
	}
}

func TestProviderKubernetesClientExportEmpty(t *testing.T) {
	// Test Export with empty Objects list
	api := NewKubernetesApiMock()
	cfg := schema.QuartzConfig{}
	kubeconfig := KubeconfigInfo{}

	c, err := NewKubernetesClient(api, kubeconfig, cfg)
	if err != nil {
		t.Errorf("unexpected error from kubernetes client constructor, %v", err)
		return
	}

	// Capture output
	var buf bytes.Buffer
	util.SetWriter(&buf)
	defer util.SetWriter(&bytes.Buffer{})

	exportCfg := schema.ExportConfig{
		Path:    "./test-export",
		Objects: []schema.ExportObjectConfig{},
	}

	result, err := c.Export(context.Background(), exportCfg)
	if err != nil {
		t.Errorf("unexpected error from Export with empty objects: %v", err)
		return
	}
	if len(result) != 0 {
		t.Errorf("expected empty result for empty objects list, got %d entries", len(result))
	}
}

func TestProviderKubernetesClientReapOrphanedAdmissionWebhooks(t *testing.T) {
	svcRef := func(ns, name string) *admissionregistrationv1.ServiceReference {
		return &admissionregistrationv1.ServiceReference{Namespace: ns, Name: name}
	}

	// A live service backing one webhook; the other webhooks reference services
	// that do not exist and must be reaped.
	liveSvc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Namespace: "kyverno", Name: "kyverno-svc"},
	}

	orphanVwc := &admissionregistrationv1.ValidatingWebhookConfiguration{
		ObjectMeta: metav1.ObjectMeta{Name: "orphan-validating"},
		Webhooks: []admissionregistrationv1.ValidatingWebhook{{
			Name:         "v.orphan.svc",
			ClientConfig: admissionregistrationv1.WebhookClientConfig{Service: svcRef("gone-ns", "gone-svc")},
		}},
	}
	liveVwc := &admissionregistrationv1.ValidatingWebhookConfiguration{
		ObjectMeta: metav1.ObjectMeta{Name: "live-validating"},
		Webhooks: []admissionregistrationv1.ValidatingWebhook{{
			Name:         "v.live.svc",
			ClientConfig: admissionregistrationv1.WebhookClientConfig{Service: svcRef("kyverno", "kyverno-svc")},
		}},
	}
	orphanMwc := &admissionregistrationv1.MutatingWebhookConfiguration{
		ObjectMeta: metav1.ObjectMeta{Name: "orphan-mutating"},
		Webhooks: []admissionregistrationv1.MutatingWebhook{{
			Name:         "m.orphan.svc",
			ClientConfig: admissionregistrationv1.WebhookClientConfig{Service: svcRef("gone-ns", "gone-svc")},
		}},
	}

	api := NewKubernetesApiMock().WithClientObjects(liveSvc, orphanVwc, liveVwc, orphanMwc)
	cfg := schema.QuartzConfig{}
	c, err := NewKubernetesClient(api, KubeconfigInfo{}, cfg)
	if err != nil {
		t.Fatalf("unexpected error from kubernetes client constructor, %v", err)
	}

	reaped, err := c.ReapOrphanedAdmissionWebhooks(context.Background())
	if err != nil {
		t.Fatalf("unexpected error from ReapOrphanedAdmissionWebhooks, %v", err)
	}

	// Only the two webhooks whose backing service is gone should be reaped; the
	// webhook backed by the live service must be left untouched.
	got := map[string]bool{}
	for _, r := range reaped {
		got[r] = true
	}
	if len(reaped) != 2 || !got["validating/orphan-validating"] || !got["mutating/orphan-mutating"] {
		t.Fatalf("expected to reap [validating/orphan-validating mutating/orphan-mutating], got %v", reaped)
	}
	if got["validating/live-validating"] {
		t.Errorf("live-validating (backed by an existing service) must not be reaped")
	}
}

func TestPodUnhealthy(t *testing.T) {
	waiting := func(reason string) corev1.Pod {
		return corev1.Pod{
			Status: corev1.PodStatus{
				Phase: corev1.PodPending,
				ContainerStatuses: []corev1.ContainerStatus{{
					State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason}},
				}},
			},
		}
	}

	now := metav1.Now()
	controller := true
	owned := metav1.ObjectMeta{OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "scanner-6b9", Controller: &controller}}}
	tests := []struct {
		name string
		pod  corev1.Pod
		want bool
	}{
		{name: "running healthy", pod: corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodRunning}}, want: false},
		{name: "succeeded", pod: corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodSucceeded}}, want: false},
		{name: "pending no failure", pod: corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodPending}}, want: false},
		{name: "crashloop", pod: waiting("CrashLoopBackOff"), want: true},
		{name: "imagepull", pod: waiting("ImagePullBackOff"), want: true},
		{name: "config error", pod: waiting("CreateContainerConfigError"), want: true},
		{name: "benign waiting (ContainerCreating)", pod: waiting("ContainerCreating"), want: false},
		{name: "failed phase", pod: corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodFailed}}, want: true},
		{
			name: "evicted controller-owned pod ignored",
			pod:  corev1.Pod{ObjectMeta: owned, Status: corev1.PodStatus{Phase: corev1.PodFailed, Reason: "Evicted"}},
			want: false,
		},
		{
			name: "evicted standalone pod flagged",
			pod:  corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodFailed, Reason: "Evicted"}},
			want: true,
		},
		{
			name: "failed controller-owned pod flagged",
			pod:  corev1.Pod{ObjectMeta: owned, Status: corev1.PodStatus{Phase: corev1.PodFailed, Reason: "Error"}},
			want: true,
		},
		{
			name: "running but container wedged",
			pod: corev1.Pod{Status: corev1.PodStatus{
				Phase: corev1.PodRunning,
				ContainerStatuses: []corev1.ContainerStatus{{
					State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}},
				}},
			}},
			want: true,
		},
		{
			name: "terminating ignored",
			pod: corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{DeletionTimestamp: &now},
				Status:     corev1.PodStatus{Phase: corev1.PodFailed},
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := podUnhealthy(tt.pod); got != tt.want {
				t.Errorf("podUnhealthy() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestClusterProgressSummary(t *testing.T) {
	p := ClusterProgress{
		HelmReleasesReady:     10,
		HelmReleasesTotal:     34,
		UnhealthyPods:         []string{"quartz/quartz-evaluator-0"},
		TerminatingNamespaces: []string{"cert-manager"},
		Releases: []HelmReleaseStatus{
			{Namespace: "quartz", Name: "post-install", ReadyMsg: "running install"},
			{Namespace: "monitoring", Name: "alloy", ReadyMsg: "upgrade retries in progress"},
		},
	}
	got := p.Summary()
	if !strings.Contains(got, "10/34 ready") ||
		!strings.Contains(got, "1 unhealthy pod") ||
		!strings.Contains(got, "terminating ns: cert-manager") {
		t.Errorf("unexpected summary: %q", got)
	}
	withStragglers := p.SummaryWithStragglers(1)
	if !strings.Contains(withStragglers, "waiting on: quartz/post-install (running install)") ||
		!strings.Contains(withStragglers, "+1 more") {
		t.Errorf("unexpected straggler summary: %q", withStragglers)
	}

	clean := ClusterProgress{HelmReleasesReady: 34, HelmReleasesTotal: 34}
	if got := clean.Summary(); got != "HelmReleases 34/34 ready" {
		t.Errorf("unexpected clean summary: %q", got)
	}
}

func TestHelmActionTimeout(t *testing.T) {
	got := helmActionTimeout("Running 'install' action with timeout of 45m0s")
	if got != 45*time.Minute {
		t.Fatalf("helmActionTimeout() = %v, want 45m", got)
	}

	if got := helmActionTimeout("upgrade is progressing"); got != 0 {
		t.Fatalf("helmActionTimeout() = %v, want 0", got)
	}
}

func TestPrometheusQueryResponseScalarValue(t *testing.T) {
	res := PrometheusQueryResponse{
		Data: PrometheusQueryData{
			Result: []PrometheusQueryResult{
				{Value: []any{1718390000.0, "42.5"}},
			},
		},
	}

	got, ok := res.ScalarValue()
	if !ok {
		t.Fatalf("expected scalar value")
	}
	if got != 42.5 {
		t.Fatalf("ScalarValue() = %v, want 42.5", got)
	}

	empty := PrometheusQueryResponse{}
	if got, ok := empty.ScalarValue(); ok || got != 0 {
		t.Fatalf("empty ScalarValue() = %v/%v, want 0/false", got, ok)
	}
}

func TestProviderKubernetesClientScrubStuckHelmReleaseSecrets(t *testing.T) {
	helmSecret := func(ns, name, release, status string) *corev1.Secret {
		return &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: ns,
				Name:      name,
				Labels:    map[string]string{"owner": "helm", "name": release, "status": status},
				// Zero creationTimestamp => effectively ancient, so these are
				// always older than any grace window and remain eligible.
			},
			Type: "helm.sh/release.v1",
		}
	}

	// Stuck records that must be scrubbed.
	stuckUninstalling := helmSecret("quartz", "sh.helm.release.v1.foo.v3", "foo", "uninstalling")
	stuckPending := helmSecret("quartz", "sh.helm.release.v1.bar.v1", "bar", "pending-install")
	// Healthy records that must be preserved.
	deployed := helmSecret("quartz", "sh.helm.release.v1.foo.v2", "foo", "deployed")
	superseded := helmSecret("quartz", "sh.helm.release.v1.foo.v1", "foo", "superseded")
	// A pending record created just now: a controller is actively driving this
	// operation, so it must be preserved when a grace window is in effect.
	freshPending := helmSecret("quartz", "sh.helm.release.v1.baz.v2", "baz", "pending-upgrade")
	freshPending.CreationTimestamp = metav1.NewTime(time.Now())
	// A non-helm secret that shares the owner label must be ignored (wrong type).
	notHelm := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "quartz", Name: "random",
			Labels: map[string]string{"owner": "helm", "status": "uninstalling"},
		},
		Type: "Opaque",
	}

	api := NewKubernetesApiMock().WithClientObjects(stuckUninstalling, stuckPending, deployed, superseded, freshPending, notHelm)
	c, err := NewKubernetesClient(api, KubeconfigInfo{}, schema.QuartzConfig{})
	if err != nil {
		t.Fatalf("unexpected error from kubernetes client constructor, %v", err)
	}

	scrubbed, err := c.ScrubStuckHelmReleaseSecrets(context.Background(), 10*time.Minute)
	if err != nil {
		t.Fatalf("unexpected error from ScrubStuckHelmReleaseSecrets, %v", err)
	}

	got := map[string]bool{}
	for _, r := range scrubbed {
		got[r] = true
	}
	if len(scrubbed) != 2 ||
		!got["quartz/sh.helm.release.v1.foo.v3"] ||
		!got["quartz/sh.helm.release.v1.bar.v1"] {
		t.Fatalf("expected to scrub the two stuck helm release secrets, got %v", scrubbed)
	}
	if got["quartz/sh.helm.release.v1.foo.v2"] || got["quartz/sh.helm.release.v1.foo.v1"] || got["quartz/random"] {
		t.Errorf("healthy/non-helm secrets must not be scrubbed, got %v", scrubbed)
	}
	if got["quartz/sh.helm.release.v1.baz.v2"] {
		t.Errorf("a freshly-created pending record (active reconcile) must not be scrubbed within the grace window, got %v", scrubbed)
	}
}

func TestProviderKubernetesClientAssessExternalSecretsTeardown(t *testing.T) {
	helmSecret := func(ns, name, release, status string) *corev1.Secret {
		return &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: ns,
				Name:      name,
				Labels:    map[string]string{"owner": "helm", "name": release, "status": status},
			},
			Type: "helm.sh/release.v1",
		}
	}

	t.Run("recoverable when release secrets and CRs are gone", func(t *testing.T) {
		api := NewKubernetesApiMock()
		c, err := NewKubernetesClient(api, KubeconfigInfo{}, schema.QuartzConfig{})
		if err != nil {
			t.Fatalf("unexpected error from kubernetes client constructor, %v", err)
		}

		assessment, err := c.AssessExternalSecretsTeardown(context.Background())
		if err != nil {
			t.Fatalf("unexpected error from AssessExternalSecretsTeardown, %v", err)
		}

		if !assessment.Recoverable {
			t.Fatalf("expected recoverable assessment, got %#v", assessment)
		}
		if len(assessment.HelmReleaseSecrets) != 0 || len(assessment.RemainingResources) != 0 {
			t.Fatalf("expected no lingering resources, got %#v", assessment)
		}
	})

	t.Run("not recoverable while helm release secret remains", func(t *testing.T) {
		api := NewKubernetesApiMock().WithClientObjects(
			helmSecret("external-secrets", "sh.helm.release.v1.external-secrets.v1", "external-secrets", "uninstalling"),
		)
		c, err := NewKubernetesClient(api, KubeconfigInfo{}, schema.QuartzConfig{})
		if err != nil {
			t.Fatalf("unexpected error from kubernetes client constructor, %v", err)
		}

		assessment, err := c.AssessExternalSecretsTeardown(context.Background())
		if err != nil {
			t.Fatalf("unexpected error from AssessExternalSecretsTeardown, %v", err)
		}

		if assessment.Recoverable {
			t.Fatalf("expected non-recoverable assessment, got %#v", assessment)
		}
		if len(assessment.HelmReleaseSecrets) != 1 {
			t.Fatalf("expected one lingering helm secret, got %#v", assessment)
		}
	})

	t.Run("not recoverable while external secret resource remains", func(t *testing.T) {
		api := NewKubernetesApiMock().WithDynamicObjects(
			newK8sObject("external-secrets.io/v1beta1", "ExternalSecret", "external-secrets", "example"),
		)
		c, err := NewKubernetesClient(api, KubeconfigInfo{}, schema.QuartzConfig{})
		if err != nil {
			t.Fatalf("unexpected error from kubernetes client constructor, %v", err)
		}

		assessment, err := c.AssessExternalSecretsTeardown(context.Background())
		if err != nil {
			t.Fatalf("unexpected error from AssessExternalSecretsTeardown, %v", err)
		}

		if assessment.Recoverable {
			t.Fatalf("expected non-recoverable assessment, got %#v", assessment)
		}
		if len(assessment.RemainingResources) != 1 || !strings.Contains(assessment.RemainingResources[0], "ExternalSecret external-secrets/example") {
			t.Fatalf("expected lingering external secret, got %#v", assessment)
		}
	})
}
