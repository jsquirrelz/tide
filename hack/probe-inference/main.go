/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Command probe-inference renders only local, deterministic test fixtures.
// It does not contact a cluster or a model. Apply only to a disposable Kind cluster.
package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	_ "embed"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"math/big"
	"os"
	"text/template"
	"time"

	"sigs.k8s.io/yaml"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/credproxy"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

//go:embed inference_fixture.py
var serverScript string

//go:embed setup.yaml
var setupTemplate string

//go:embed check.py
var checkScript string

//go:embed check.yaml
var checkTemplate string

//go:embed seed.py
var seedScript string

const namespace = "test"
const projectUID = "endpoint-fixture"
const signingKey = "fixture-only-signing-key-at-least-32-bytes"

func main() {
	stage := flag.String("stage", "setup", "setup, jobs, or check (apply each after its predecessor completes)")
	runtimeImage := flag.String("runtime-image", "tide-endpoints-runtime:local", "locally loaded runtime image")
	proxyImage := flag.String("proxy-image", "tide-endpoints-credproxy:local", "locally loaded credential proxy image")
	checkoutImage := flag.String("checkout-image", "tide-stage-check-push:20261001",
		"locally loaded exact-checkpoint worker")
	checkInput := flag.String("check-input", "", "stage-check-jobs: JSON captured from the seed Job")
	negativeCheck := flag.Bool("negative-check", false, "Stage check fixture: run/capture a failing integration gate")
	flag.Parse()
	var items []any
	var err error
	switch *stage {
	case "setup":
		items, err = setup(*runtimeImage)
	case "check":
		items, err = render(checkTemplate, map[string]string{"Image": *runtimeImage, "Check": checkScript})
	case "jobs":
		items, err = jobs(*runtimeImage, *proxyImage)
	case "stage-check-setup":
		items, err = stageCheckSetup(*runtimeImage)
	case "stage-check-jobs":
		items, err = stageCheckJobs(*runtimeImage, *proxyImage, *checkoutImage, *checkInput, *negativeCheck)
	case "stage-check-check":
		script := stageCheckScript
		if *checkInput != "" {
			var encoded []byte
			encoded, err = os.ReadFile(*checkInput)
			if err != nil {
				break
			}
			literal, encodeErr := json.Marshal(string(encoded))
			if encodeErr != nil {
				err = encodeErr
				break
			}
			script = "import json\nCONTEXT=json.loads(" + string(literal) + ")\n" + script
		}
		if *negativeCheck {
			script = "NEGATIVE = True\n" + script
		}
		items, err = render(checkTemplate, map[string]string{"Image": *runtimeImage, "Check": script})
	default:
		err = fmt.Errorf("stage must be setup, jobs, or check")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	rendered := map[string]any{"apiVersion": "v1", "kind": "List", "items": items}
	if err := json.NewEncoder(os.Stdout).Encode(rendered); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func cert() (string, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	certificate := &x509.Certificate{SerialNumber: big.NewInt(1),
		Subject:               pkix.Name{CommonName: "inference.test.svc"},
		DNSNames:              []string{"inference.test.svc"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA:                  true,
		BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, certificate, certificate, &key.PublicKey, key)
	if err != nil {
		return "", "", err
	}
	private, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", "", err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: private})
	return string(certPEM), string(keyPEM), nil
}

func setup(image string) ([]any, error) {
	certificate, key, err := cert()
	if err != nil {
		return nil, err
	}
	values := map[string]string{"Image": image, "Certificate": certificate, "Key": key,
		"Server": serverScript, "Seed": seedScript}
	return render(setupTemplate, values)
}

func render(source string, values map[string]string) ([]any, error) {
	jsonValue := func(v any) (string, error) { b, e := json.Marshal(v); return string(b), e }
	tmpl, err := template.New("fixture").Funcs(template.FuncMap{"json": jsonValue}).Parse(source)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, values); err != nil {
		return nil, err
	}
	var result struct {
		Items []any `json:"items"`
	}
	if err := yaml.Unmarshal(buf.Bytes(), &result); err != nil {
		return nil, err
	}
	return result.Items, nil
}

func jobs(image, proxy string) ([]any, error) {
	input, output := int64(20), int64(40)
	e := dispatch.InferenceEndpoint{Name: "fixture",
		Namespaces:            []string{namespace},
		Protocol:              dispatch.ProtocolOpenAIChat,
		BaseURL:               "https://inference.test.svc/api/v1",
		Model:                 "fixture-coder",
		Revision:              "fixture-r1",
		SecretName:            "inference-key",
		SecretKey:             "api-key",
		CASecretName:          "inference-tls",
		MaxConcurrent:         3,
		ReserveCents:          10,
		UsageMode:             "fixed",
		InputCentsPerMillion:  &input,
		OutputCentsPerMillion: &output}.WithDigest()
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "fixture", Namespace: namespace, UID: projectUID}}
	var items []any
	for _, role := range []string{"planner", "executor", "verifier"} {
		uid := "fixture-" + role
		task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: uid, Namespace: namespace, UID: types.UID(uid)}}
		token, err := credproxy.Sign([]byte(signingKey), uid, 15*time.Minute)
		if err != nil {
			return nil, err
		}
		in := dispatch.EnvelopeIn{APIVersion: dispatch.APIVersionV1Alpha1,
			Kind:          dispatch.KindTaskEnvelopeIn,
			TaskUID:       uid,
			Role:          role,
			Level:         "task",
			Prompt:        "Execute the deterministic fixture.",
			Branch:        "main",
			SignedToken:   token,
			ProxyEndpoint: "https://127.0.0.1:8443",
			Provider: dispatch.ProviderSpec{Vendor: e.Vendor(),
				Model:       e.Model,
				EndpointRef: e.Name,
				Endpoint:    &e},
			DeclaredOutputPaths: []string{"result.txt"}}
		if role == "planner" {
			in.Level = "plan"
		}
		if role == "verifier" {
			in.Verify = &dispatch.VerifyContext{GateCommand: "test -f README.md", Commands: []string{"test -f README.md"}}
		}
		raw, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		job, err := podjob.BuildJobSpecChecked(podjob.BuildOptions{Kind: podjob.JobKind(role),
			Task:           task,
			ParentObj:      task,
			Level:          in.Level,
			Project:        project,
			ProjectUID:     projectUID,
			Attempt:        1,
			SignedToken:    token,
			EnvelopeInJSON: raw,
			SubagentImage:  image,
			CredproxyImage: proxy,
			PVCName:        "tide-projects",
			ReadOnly:       role == "verifier",
			AgentName:      "Fixture",
			AgentEmail:     "fixture@example.invalid"})
		if err != nil {
			return nil, err
		}
		job.TypeMeta = metav1.TypeMeta{APIVersion: batchv1.SchemeGroupVersion.String(), Kind: "Job"}
		job.Spec.BackoffLimit = new(int32(0))
		for i := range job.Spec.Template.Spec.Containers {
			job.Spec.Template.Spec.Containers[i].ImagePullPolicy = corev1.PullNever
		}
		items = append(items, job)
	}
	return items, nil
}
