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

// AdmissionLeaseSessionSeconds times each Lease-held session (Run), from its
// first read of the Lease to its release, by site. Every Task and Stage of a
// Project waits on that one Lease, so this is the time each session takes
// from all of its siblings.
var AdmissionLeaseSessionSeconds = prometheus.NewHistogramVec(prometheus.HistogramOpts{
	Name:    "tide_stage_admission_lease_session_seconds",
	Help:    "Seconds each Project admission Lease-held session held the Lease, from its first read to its release, by site.",
	Buckets: []float64{0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 30},
}, []string{"site"})

// NativeCatalogReadsTotal counts reads of a retained Git reference catalog by
// native observation: one per pass capture, fence and write recapture, and one
// per observation outside a pass.
var NativeCatalogReadsTotal = prometheus.NewCounter(prometheus.CounterOpts{
	Name: "tide_stage_native_catalog_reads_total",
	Help: "Reads of a retained Git reference catalog by native observation.",
})

// NativeObjectReadsTotal counts native observation's Git object reads by how
// they were answered: cache (a verified object whose loose file is unchanged),
// disk (read through go-git), and at a fence fence-stamp (an unchanged loose
// file) or fence-disk (reread through the uncached storer).
var NativeObjectReadsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "tide_stage_native_object_reads_total",
	Help: "Git object reads by native observation, by how they were answered.",
}, []string{"read"})

// StageRepositoryOpensTotal counts opens of a Project's Stage workspace
// repository.
var StageRepositoryOpensTotal = prometheus.NewCounter(prometheus.CounterOpts{
	Name: "tide_stage_repository_opens_total",
	Help: "Opens of a Project's Stage workspace repository.",
})

func init() {
	metrics.Registry.MustRegister(AdmissionLeaseContentionTotal, AdmissionLeaseAcquisitionsTotal, AdmissionLeaseSessionSeconds, NativeCatalogReadsTotal, NativeObjectReadsTotal, StageRepositoryOpensTotal)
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
// and returns err unchanged, so callers keep comparing the exact sentinel. A
// contended attempt whose ctx carries a wake waits for its turn after a
// release (admissionLeaseWakes); seen is the release count read before the
// attempt. An acquisition ends the turn of the waiter that took it.
func (s AdmissionLeaseStore) observeAcquisition(ctx context.Context, project *tidev1alpha3.Project, holder string, seen uint64, err error) error {
	switch err { //nolint:errorlint // only the exact contention sentinel
	case nil:
		AdmissionLeaseAcquisitionsTotal.WithLabelValues(siteLabel(s.Site)).Inc()
		if project != nil {
			admissionLeaseWakes.acquired(ctx, project.UID)
		}
	case ErrAdmissionLeaseBusy:
		recordLeaseContention(ctx, s.Site, holder, "requeued", project)
		if project != nil {
			admissionLeaseWakes.wait(ctx, project.UID, seen)
		}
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
