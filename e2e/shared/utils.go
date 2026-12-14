// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and Greenhouse contributors
// SPDX-License-Identifier: Apache-2.0

package shared

import (
	"bytes"
	"fmt"
	"io"

	kyaml "k8s.io/apimachinery/pkg/util/yaml"
	ctrl "sigs.k8s.io/controller-runtime"
)

func Log(args ...any) {
	msg := fmt.Sprint(args...)
	ctrl.Log.Info("===== 🤖 " + msg)
}

func Logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	ctrl.Log.Info("===== 🤖 " + msg)
}

func LogErr(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	ctrl.Log.Info("===== 😵 " + msg)
}

// FromYamlToK8sObject - Converts a YAML document to a Kubernetes object
// if yaml contains multiple documents, then corresponding kubernetes objects should be provided
func FromYamlToK8sObject(doc string, resources ...any) error {
	yamlBytes := []byte(doc)
	dec := kyaml.NewDocumentDecoder(io.NopCloser(bytes.NewReader(yamlBytes)))
	buffer := make([]byte, len(yamlBytes))

	for _, resource := range resources {
		n, err := dec.Read(buffer)
		if err != nil {
			return err
		}
		err = kyaml.Unmarshal(buffer[:n], resource)
		if err != nil {
			return err
		}
	}
	return nil
}
