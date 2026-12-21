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

package stage

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/prometheus/client_golang/prometheus"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

// AdmissionLeaseContentionTotal counts Project admission Lease acquisitions
// that found another live holder. Labels name the contending site, the holding
// site read from the holder identity, and the outcome: requeued for a manager
// session that retries later, operator_timeout for an operator command that
// gave up. Sites are code constants, so cardinality stays bounded; the Project
// is named only in the log.
var AdmissionLeaseContentionTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "tide_stage_admission_lease_contention_total",
	Help: "Project admission Lease acquisitions that found another live holder, by contending site, holding site and outcome (requeued, operator_timeout).",
}, []string{"site", "holder", "outcome"})

// AdmissionLeaseAcquisitionsTotal counts successful Project admission Lease
// acquisitions by site. Each one costs at least a claim and a release write,
// so its rate by site attributes the Lease write rate a Project causes.
var AdmissionLeaseAcquisitionsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "tide_stage_admission_lease_acquisitions_total",
	Help: "Successful Project admission Lease acquisitions, by acquiring site.",
}, []string{"site"})

func init() {
	metrics.Registry.MustRegister(AdmissionLeaseContentionTotal, AdmissionLeaseAcquisitionsTotal)
}

// leaseSite matches a Site prefix. Anything else, including a holder from a
// manager that predates Sites, is reported as unknown.
var leaseSite = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)

func holderSite(holder string) string {
	if site, _, ok := strings.Cut(holder, "/"); ok && leaseSite.MatchString(site) {
		return site
	}
	return "unknown"
}

func describeHolder(holder string) string {
	if holder == "" {
		return "another worker"
	}
	return strconv.Quote(holder)
}

// observeAcquisition records an acquisition or a contended manager attempt
// and returns err unchanged, so callers keep comparing the exact sentinel.
func (s AdmissionLeaseStore) observeAcquisition(ctx context.Context, project *tidev1alpha3.Project, holder string, err error) error {
	switch err { //nolint:errorlint // only the exact contention sentinel
	case nil:
		AdmissionLeaseAcquisitionsTotal.WithLabelValues(siteLabel(s.Site)).Inc()
	case ErrAdmissionLeaseBusy:
		recordLeaseContention(ctx, s.Site, holder, "requeued", project)
	}
	return err
}

func siteLabel(site string) string {
	if site == "" {
		return "unknown"
	}
	return site
}

func recordLeaseContention(ctx context.Context, site, holder, outcome string, project *tidev1alpha3.Project) {
	site = siteLabel(site)
	name := ""
	if project != nil {
		name = project.Name
	}
	AdmissionLeaseContentionTotal.WithLabelValues(site, holderSite(holder), outcome).Inc()
	logf.FromContext(ctx).V(1).Info("Project admission Lease contended", "site", site, "holder", describeHolder(holder), "outcome", outcome, "project", name)
}
