package main

import (
	"context"
	"fmt"

	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Startup recovery uses direct reads, with the same installation boundary as
// the manager cache. Cluster installations retain the complete inventory.
func managerRecoveryReader(reader client.Reader, namespace string) client.Reader {
	if namespace == "" {
		return reader
	}
	return recoveryNamespaceReader{Reader: reader, namespace: namespace}
}

type recoveryNamespaceReader struct {
	client.Reader
	namespace string
}

func (r recoveryNamespaceReader) Get(
	ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption,
) error {
	if key.Namespace != r.namespace {
		return fmt.Errorf("recovery read outside installation namespace")
	}
	return r.Reader.Get(ctx, key, obj, opts...)
}

func (r recoveryNamespaceReader) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	var options client.ListOptions
	options.ApplyOptions(opts)
	if options.Namespace != "" && options.Namespace != r.namespace {
		return fmt.Errorf("recovery list outside installation namespace")
	}
	options.Namespace = r.namespace
	return r.Reader.List(ctx, list, &options)
}
