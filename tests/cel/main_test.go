/*
Copyright 2023 The Kubernetes Authors.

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

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	v1 "sigs.k8s.io/gateway-api/apis/v1"
	"sigs.k8s.io/gateway-api/apis/v1beta1"
	apisxv1alpha1 "sigs.k8s.io/gateway-api/apisx/v1alpha1"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

var k8sClient client.Client

func TestMain(m *testing.M) {
	scheme := runtime.NewScheme()
	var restConfig *rest.Config
	var testEnv *envtest.Environment
	var err error

	v1beta1.Install(scheme)
	v1.Install(scheme)
	apisxv1alpha1.Install(scheme)

	// Add core APIs in case we refer secrets, services and configmaps
	corev1.AddToScheme(scheme)

	// If one wants to use a local cluster, a KUBECONFIG envvar should be passed,
	// otherwise testenv will be used
	kubeconfig := os.Getenv("KUBECONFIG")
	if kubeconfig != "" {
		restConfig, err = clientcmd.BuildConfigFromFlags("", kubeconfig)
		if err != nil {
			panic(fmt.Sprintf("Failed to get restConfig from BuildConfigFromFlags: %v", err))
		}
	} else {
		// The version used here MUST reflect the available versions at
		// controller-runtime repo: https://raw.githubusercontent.com/kubernetes-sigs/controller-tools/HEAD/envtest-releases.yaml
		// If the envvar is not passed, the latest GA will be used
		k8sVersion := os.Getenv("K8S_VERSION")

		crdChannel := "standard"
		if requestedCRDChannel, ok := os.LookupEnv("CRD_CHANNEL"); ok {
			crdChannel = requestedCRDChannel
		}

		testEnv = &envtest.Environment{
			Scheme:                      scheme,
			ErrorIfCRDPathMissing:       true,
			DownloadBinaryAssets:        true,
			DownloadBinaryAssetsVersion: k8sVersion,
			CRDInstallOptions: envtest.CRDInstallOptions{
				Paths: []string{
					filepath.Join("..", "..", "config", "crd", crdChannel),
				},
				CleanUpAfterUse: true,
			},
		}

		restConfig, err = testEnv.Start()
		if err != nil {
			panic(fmt.Sprintf("Error initializing test environment: %v", err))
		}
	}

	k8sClient, err = client.New(restConfig, client.Options{
		Scheme: scheme,
	})
	if err != nil {
		panic(fmt.Sprintf("Error initializing Kubernetes client: %v", err))
	}

	rc := m.Run()
	if testEnv != nil {
		if err := testEnv.Stop(); err != nil {
			panic(fmt.Sprintf("error stopping test environment: %v", err))
		}
	}

	os.Exit(rc)
}

func celErrorStringMatches(got, want string) bool {
	// Starting in k8s v1.32, some CEL error messages changed to use "more" instead of "longer"
	alternativeWant := strings.ReplaceAll(want, "more", "longer")
	if strings.Contains(got, want) || strings.Contains(got, alternativeWant) {
		return true
	}

	// Newer k8s versions changed the minLength=1 error message from
	// "in body should be at least 1 chars long" to "Too short: must be at least 1 character".
	if want == "Too short: must be at least 1 character" {
		return strings.Contains(got, "in body should be at least 1 chars long")
	}

	return false
}
