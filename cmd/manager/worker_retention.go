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

package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/manager"

	"github.com/jsquirrelz/tide/internal/podreceipt"
)

// Cleanup is opt-in and needs an explicit namespace, even for a cluster manager.
// Its additional Pod deletion grant belongs to that namespace only.
func registerWorkerRetention(mgr manager.Manager, watchNamespace string) error {
	ns, raw := os.Getenv("TIDE_WORKER_POD_NAMESPACE"), os.Getenv("TIDE_WORKER_POD_RETENTION")
	if ns == "" && raw == "" {
		return nil
	}
	age, err := time.ParseDuration(raw)
	if err != nil || age < podreceipt.MinAge || len(validation.IsDNS1123Label(ns)) > 0 ||
		watchNamespace != "" && ns != watchNamespace {
		return fmt.Errorf("worker Pod retention requires one watched namespace and a duration of at least 10m")
	}
	return mgr.Add(manager.RunnableFunc(func(ctx context.Context) error {
		log := ctrl.LoggerFrom(ctx)
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-ticker.C:
				report, err := podreceipt.Sweep(ctx, mgr.GetAPIReader(), mgr.GetClient(), ns, age, true, 50)
				if err != nil && ctx.Err() == nil {
					log.Error(err, "could not compact worker receipts", "namespace", ns)
				}
				if report.Removed > 0 || report.Held > 0 {
					log.Info("checked finished worker Pods", "removed", report.Removed, "held", report.Held, "namespace", ns)
				}
			}
		}
	}))
}
