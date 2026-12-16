// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and Greenhouse contributors
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"
	"github.com/vladimirvivien/gexe"
	"gopkg.in/yaml.v3"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/json"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/cloudoperators/greenhouse/internal/clientutil"
	helminternal "github.com/cloudoperators/greenhouse/internal/helm"
	"github.com/cloudoperators/greenhouse/internal/util"

	greenhousev1alpha1 "github.com/cloudoperators/greenhouse/api/v1alpha1"
)

const (
	PluginDefinitionKind        = "PluginDefinition"
	ClusterPluginDefinitionKind = "ClusterPluginDefinition"
	PluginPresetKind            = "PluginPreset"
)

func init() {
	pluginCmd.AddCommand(newPluginTemplateCmd())
}

func newPluginTemplateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "template",
		Short: "Template a Plugin's Helm Chart",
		Long:  "Template the Helm Chart for a Plugin created from a PluginPreset, either from local files or from a remote cluster",
	}

	cmd.AddCommand(newPluginTemplateLocalCmd())
	cmd.AddCommand(newPluginTemplateRemoteCmd())

	return cmd
}

type PluginTemplateLocalOptions struct {
	pluginPresetPath     string
	pluginDefinitionPath string
	clusterName          string

	pluginPreset     *greenhousev1alpha1.PluginPreset
	pluginDefinition *greenhousev1alpha1.ClusterPluginDefinition
	values           []greenhousev1alpha1.PluginOptionValue
}

func newPluginTemplateLocalCmd() *cobra.Command {
	o := &PluginTemplateLocalOptions{}

	cmd := &cobra.Command{
		Use:   "local",
		Short: "Template the Helm Chart for a Plugin from local files",
		Long: `The command performs a helm template on the Helm Chart referenced by the PluginPreset using local YAML files.
		PluginPreset and (Cluster-)PluginDefinition needs to match. Values are defaulted from (Cluster-)PluginDefinition,
		PluginPreset and optionally from ClusterOptionOverrides. References to Secrets and .global.greenhouse
		values are defaulted to their value name.
		e.g. .global.greenhouse.baseDomain: ".global.greenhouse.baseDomain"`,
		PreRunE: func(cmd *cobra.Command, args []string) error {
			helm := gexe.ProgAvail("helm")
			if strings.TrimSpace(helm) == "" {
				return errors.New("please install helm first, see https://helm.sh/docs/intro/install/")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := o.validate(); err != nil {
				return err
			}

			if err := o.complete(); err != nil {
				return err
			}

			return o.run()
		},
	}

	cmd.Flags().StringVar(&o.pluginPresetPath, "pluginpreset", "", "Path to PluginPreset YAML file (required)")
	cmd.Flags().StringVar(&o.pluginDefinitionPath, "plugindefinition", "", "Path to (Cluster-)PluginDefinition YAML file (required)")
	cmd.Flags().StringVar(&o.clusterName, "cluster", "", "Cluster name (required)")

	if err := cmd.MarkFlagRequired("pluginpreset"); err != nil {
		setupLog.Error(err, "Flag could not set as required", "pluginpreset")
	}

	if err := cmd.MarkFlagRequired("plugindefinition"); err != nil {
		setupLog.Error(err, "Flag could not set as required", "plugindefinition")
	}

	if err := cmd.MarkFlagRequired("cluster"); err != nil {
		setupLog.Error(err, "Flag could not set as required", "cluster")
	}

	return cmd
}

type PluginTemplateRemoteOptions struct {
	pluginPresetName string
	organizationName string
	clusterName      string
	kubeconfig       string
	kubecontext      string
	baseDomain       string

	k8sClient            client.Client
	pluginPreset         *greenhousev1alpha1.PluginPreset
	pluginDefinitionSpec greenhousev1alpha1.PluginDefinitionSpec
	pluginDefinitionName string
	organization         *greenhousev1alpha1.Organization
	cluster              *greenhousev1alpha1.Cluster
	values               []greenhousev1alpha1.PluginOptionValue
}

func newPluginTemplateRemoteCmd() *cobra.Command {
	o := &PluginTemplateRemoteOptions{}

	cmd := &cobra.Command{
		Use:   "remote",
		Short: "Template the Helm Chart for a Plugin from a remote cluster",
		Long: `Fetch PluginPreset, Organization, and Cluster from a remote Greenhouse cluster and template the Helm Chart.
		This command connects to a Greenhouse cluster via kubeconfig and retrieves the actual resources.
		Values are defaulted from the real Organization and Cluster data. Secret references are replaced with
		name/key literals (e.g., "secretName/secretKey") to allow templating without exposing sensitive data.`,
		PreRunE: func(cmd *cobra.Command, args []string) error {
			helm := gexe.ProgAvail("helm")
			if strings.TrimSpace(helm) == "" {
				return errors.New("please install helm first, see https://helm.sh/docs/intro/install/")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := o.validate(); err != nil {
				return err
			}

			if err := o.complete(); err != nil {
				return err
			}

			return o.run()
		},
	}

	cmd.Flags().StringVar(&o.pluginPresetName, "pluginpreset", "", "Name of the PluginPreset (required)")
	cmd.Flags().StringVar(&o.organizationName, "organization", "", "Name of the Organization (required)")
	cmd.Flags().StringVar(&o.clusterName, "cluster", "", "Name of the Cluster (required)")
	cmd.Flags().StringVar(&o.kubeconfig, "kubeconfig", "", "Path to kubeconfig file (defaults to $KUBECONFIG or ~/.kube/config)")
	cmd.Flags().StringVar(&o.kubecontext, "kubecontext", "", "Kubeconfig context to use (defaults to current-context)")
	cmd.Flags().StringVar(&o.baseDomain, "base-domain", "example.com", "Base domain for exposed services (global.greenhouse.baseDomain)")

	if err := cmd.MarkFlagRequired("pluginpreset"); err != nil {
		setupLog.Error(err, "Flag could not set as required", "pluginpreset")
	}

	if err := cmd.MarkFlagRequired("organization"); err != nil {
		setupLog.Error(err, "Flag could not set as required", "organization")
	}

	if err := cmd.MarkFlagRequired("cluster"); err != nil {
		setupLog.Error(err, "Flag could not set as required", "cluster")
	}

	return cmd
}

func (o *PluginTemplateLocalOptions) validate() error {
	if _, err := os.Stat(o.pluginPresetPath); os.IsNotExist(err) {
		return fmt.Errorf("PluginPreset file does not exist: %s", o.pluginPresetPath)
	}

	if _, err := os.Stat(o.pluginDefinitionPath); os.IsNotExist(err) {
		return fmt.Errorf("ClusterPluginDefinition file does not exist: %s", o.pluginDefinitionPath)
	}

	return nil
}

func (o *PluginTemplateLocalOptions) complete() error {
	var err error
	o.pluginDefinition, err = loadFromFile[greenhousev1alpha1.ClusterPluginDefinition](o.pluginDefinitionPath)
	if err != nil {
		return err
	}

	o.pluginPreset, err = loadFromFile[greenhousev1alpha1.PluginPreset](o.pluginPresetPath)
	if err != nil {
		return err
	}

	if err := o.validateCompatibility(); err != nil {
		return err
	}

	if err := o.prepareValues(); err != nil {
		return err
	}

	return nil
}

func (o *PluginTemplateLocalOptions) run() error {
	return runHelmTemplateForPlugin(o.pluginPreset, o.pluginDefinition, o.values)
}

func (o *PluginTemplateLocalOptions) validateCompatibility() error {
	return validatePluginCompatibility(o.pluginPreset, o.pluginDefinition, o.pluginPresetPath, o.pluginDefinitionPath)
}

func (o *PluginTemplateLocalOptions) prepareValues() error {
	greenhouseValues, err := o.getGreenhouseValuesForTemplate()
	if err != nil {
		return err
	}

	o.values = preparePluginValues(o.pluginDefinition.Spec.Options, greenhouseValues, util.ConvertToPluginOptionValues(o.pluginPreset.Spec.Plugin.OptionValues), o.getClusterSpecificOverrides())
	return nil
}

func (o *PluginTemplateLocalOptions) getGreenhouseValuesForTemplate() ([]greenhousev1alpha1.PluginOptionValue, error) {
	literalPaths := []string{
		"global.greenhouse.baseDomain",
		"global.greenhouse.ownedBy",
	}

	var values []greenhousev1alpha1.PluginOptionValue

	for _, path := range literalPaths {
		value, err := createPluginOptionValue(path, path)
		if err != nil {
			return nil, fmt.Errorf("failed to create greenhouse value for %s: %w", path, err)
		}
		values = append(values, *value)
	}

	if o.pluginPreset.Namespace != "" {
		orgValue, err := createPluginOptionValue("global.greenhouse.organizationName", o.pluginPreset.Namespace)
		if err != nil {
			return nil, fmt.Errorf("failed to create organization name value: %w", err)
		}
		values = append(values, *orgValue)
	}

	if o.clusterName != "" {
		clusterValue, err := createPluginOptionValue("global.greenhouse.clusterName", o.clusterName)
		if err != nil {
			return nil, fmt.Errorf("failed to create cluster name value: %w", err)
		}
		values = append(values, *clusterValue)
	}

	return values, nil
}

func (o *PluginTemplateLocalOptions) getClusterSpecificOverrides() []greenhousev1alpha1.PluginOptionValue {
	return getClusterOverrides(o.pluginPreset, o.clusterName)
}

func (o *PluginTemplateRemoteOptions) validate() error {
	if o.pluginPresetName == "" {
		return errors.New("pluginpreset name is required")
	}
	if o.organizationName == "" {
		return errors.New("organization name is required")
	}
	if o.clusterName == "" {
		return errors.New("cluster name is required")
	}
	return nil
}

func (o *PluginTemplateRemoteOptions) complete() error {
	restConfig, err := o.loadKubeconfig()
	if err != nil {
		return fmt.Errorf("failed to load kubeconfig: %w", err)
	}

	o.k8sClient, err = clientutil.NewK8sClient(restConfig)
	if err != nil {
		return fmt.Errorf("failed to create Kubernetes client: %w", err)
	}

	ctx := context.Background()

	o.organization = &greenhousev1alpha1.Organization{}
	if err := o.k8sClient.Get(ctx, client.ObjectKey{Name: o.organizationName}, o.organization); err != nil {
		return fmt.Errorf("failed to fetch Organization %q: %w", o.organizationName, err)
	}

	o.pluginPreset = &greenhousev1alpha1.PluginPreset{}
	if err := o.k8sClient.Get(ctx, client.ObjectKey{Name: o.pluginPresetName, Namespace: o.organizationName}, o.pluginPreset); err != nil {
		return fmt.Errorf("failed to fetch PluginPreset %q in namespace %q: %w", o.pluginPresetName, o.organizationName, err)
	}

	o.cluster = &greenhousev1alpha1.Cluster{}
	if err := o.k8sClient.Get(ctx, client.ObjectKey{Name: o.clusterName, Namespace: o.organizationName}, o.cluster); err != nil {
		return fmt.Errorf("failed to fetch Cluster %q in namespace %q: %w", o.clusterName, o.organizationName, err)
	}

	pluginDefRef := o.pluginPreset.Spec.Plugin.PluginDefinitionRef
	pluginDefName := pluginDefRef.Name

	var fetchErr error
	if pluginDefRef.Kind == "" || pluginDefRef.Kind == PluginDefinitionKind {
		namespacedDef := &greenhousev1alpha1.PluginDefinition{}
		fetchErr = o.k8sClient.Get(ctx, client.ObjectKey{Name: pluginDefName, Namespace: o.organizationName}, namespacedDef)
		if fetchErr != nil {
			return fmt.Errorf("failed to fetch PluginDefinition %q in namespace %q: %w", pluginDefName, o.organizationName, fetchErr)
		}
		o.pluginDefinitionSpec = namespacedDef.Spec
		o.pluginDefinitionName = namespacedDef.Name
	} else {
		clusterDef := &greenhousev1alpha1.ClusterPluginDefinition{}
		fetchErr = o.k8sClient.Get(ctx, client.ObjectKey{Name: pluginDefName}, clusterDef)
		if fetchErr != nil {
			return fmt.Errorf("failed to fetch ClusterPluginDefinition %q: %w", pluginDefName, fetchErr)
		}
		o.pluginDefinitionSpec = clusterDef.Spec
		o.pluginDefinitionName = clusterDef.Name
	}

	if err := o.validateCompatibility(); err != nil {
		return err
	}

	if err := o.prepareValues(); err != nil {
		return err
	}

	return nil
}

func (o *PluginTemplateRemoteOptions) run() error {
	return runHelmTemplateForPlugin(o.pluginPreset, &greenhousev1alpha1.ClusterPluginDefinition{
		ObjectMeta: metav1.ObjectMeta{Name: o.pluginDefinitionName},
		Spec:       o.pluginDefinitionSpec,
	}, o.values)
}

func (o *PluginTemplateRemoteOptions) loadKubeconfig() (*rest.Config, error) {
	loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
	if o.kubeconfig != "" {
		loadingRules.ExplicitPath = o.kubeconfig
	}

	configOverrides := &clientcmd.ConfigOverrides{}
	if o.kubecontext != "" {
		configOverrides.CurrentContext = o.kubecontext
	}

	kubeConfig := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, configOverrides)
	return kubeConfig.ClientConfig()
}

func (o *PluginTemplateRemoteOptions) validateCompatibility() error {
	return validatePluginCompatibility(o.pluginPreset, &greenhousev1alpha1.ClusterPluginDefinition{
		ObjectMeta: metav1.ObjectMeta{Name: o.pluginDefinitionName},
		Spec:       o.pluginDefinitionSpec,
	}, "", "")
}

func (o *PluginTemplateRemoteOptions) prepareValues() error {
	greenhouseValues, err := o.getGreenhouseValuesForTemplate()
	if err != nil {
		return err
	}

	o.values = preparePluginValues(o.pluginDefinitionSpec.Options, greenhouseValues, util.ConvertToPluginOptionValues(o.pluginPreset.Spec.Plugin.OptionValues), o.getClusterSpecificOverrides())
	return nil
}

func (o *PluginTemplateRemoteOptions) getGreenhouseValuesForTemplate() ([]greenhousev1alpha1.PluginOptionValue, error) {
	var values []greenhousev1alpha1.PluginOptionValue

	if o.organization.Spec.MappedOrgAdminIDPGroup != "" {
		value, err := createPluginOptionValue("global.greenhouse.ownedBy", o.organization.Spec.MappedOrgAdminIDPGroup)
		if err != nil {
			return nil, fmt.Errorf("failed to create ownedBy value: %w", err)
		}
		values = append(values, *value)
	}

	baseDomainValue, err := createPluginOptionValue("global.greenhouse.baseDomain", o.baseDomain)
	if err != nil {
		return nil, fmt.Errorf("failed to create baseDomain value: %w", err)
	}
	values = append(values, *baseDomainValue)

	orgValue, err := createPluginOptionValue("global.greenhouse.organizationName", o.organizationName)
	if err != nil {
		return nil, fmt.Errorf("failed to create organization name value: %w", err)
	}
	values = append(values, *orgValue)

	clusterValue, err := createPluginOptionValue("global.greenhouse.clusterName", o.clusterName)
	if err != nil {
		return nil, fmt.Errorf("failed to create cluster name value: %w", err)
	}
	values = append(values, *clusterValue)

	return values, nil
}

func (o *PluginTemplateRemoteOptions) getClusterSpecificOverrides() []greenhousev1alpha1.PluginOptionValue {
	return getClusterOverrides(o.pluginPreset, o.clusterName)
}

func createPluginOptionValue(name, value string) (*greenhousev1alpha1.PluginOptionValue, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return &greenhousev1alpha1.PluginOptionValue{Name: name, Value: &apiextensionsv1.JSON{Raw: raw}}, nil
}

func getClusterOverrides(pluginPreset *greenhousev1alpha1.PluginPreset, clusterName string) []greenhousev1alpha1.PluginOptionValue {
	for _, override := range pluginPreset.Spec.ClusterOptionOverrides {
		if override.ClusterName == clusterName {
			return util.ConvertToPluginOptionValues(override.Overrides)
		}
	}
	return []greenhousev1alpha1.PluginOptionValue{}
}

func validatePluginCompatibility(pluginPreset *greenhousev1alpha1.PluginPreset, pluginDefinition *greenhousev1alpha1.ClusterPluginDefinition, presetPath, definitionPath string) error {
	if presetPath != "" && pluginPreset.Kind != "PluginPreset" {
		return fmt.Errorf("expected PluginPreset kind, got %q in file %s", pluginPreset.Kind, presetPath)
	}

	if definitionPath != "" && pluginDefinition.Kind != ClusterPluginDefinitionKind && pluginDefinition.Kind != PluginDefinitionKind {
		return fmt.Errorf("expected either %s or %s kind, got %q in file %s", ClusterPluginDefinitionKind, PluginDefinitionKind, pluginDefinition.Kind, definitionPath)
	}

	expectedPluginDef := pluginPreset.Spec.Plugin.PluginDefinitionRef.Name
	actualPluginDef := pluginDefinition.Name
	if expectedPluginDef != actualPluginDef {
		return fmt.Errorf("PluginPreset references (Cluster-)PluginDefinition '%s' but provided file defines '%s'", expectedPluginDef, actualPluginDef)
	}

	if pluginDefinition.Spec.HelmChart == nil {
		return fmt.Errorf("(Cluster-)PluginDefinition '%s' must have a HelmChart reference", actualPluginDef)
	}

	return nil
}

func preparePluginValues(pluginDefOptions []greenhousev1alpha1.PluginOption, greenhouseValues, presetValues, clusterOverrides []greenhousev1alpha1.PluginOptionValue) []greenhousev1alpha1.PluginOptionValue {
	values := helminternal.MergePluginAndPluginOptionValueSlice(pluginDefOptions, greenhouseValues)
	values = helminternal.MergePluginOptionValues(values, presetValues)
	values = helminternal.MergePluginOptionValues(values, clusterOverrides)
	values = processSecretsToLiterals(values)
	return helminternal.StripExcludedGreenhouseValues(values)
}

func processSecretsToLiterals(values []greenhousev1alpha1.PluginOptionValue) []greenhousev1alpha1.PluginOptionValue {
	for i := range values {
		if values[i].ValueFrom != nil && values[i].ValueFrom.Secret != nil {
			literal := fmt.Sprintf("%s/%s", values[i].ValueFrom.Secret.Name, values[i].ValueFrom.Secret.Key)
			raw, err := json.Marshal(literal)
			if err != nil {
				continue
			}
			values[i].Value = &apiextensionsv1.JSON{Raw: raw}
			values[i].ValueFrom = nil
		}
	}
	return values
}

func runHelmTemplateForPlugin(pluginPreset *greenhousev1alpha1.PluginPreset, pluginDefinition *greenhousev1alpha1.ClusterPluginDefinition, values []greenhousev1alpha1.PluginOptionValue) error {
	helmValues, err := helminternal.ConvertFlatValuesToHelmValues(values)
	if err != nil {
		return err
	}

	valuesYAML, err := yaml.Marshal(helmValues)
	if err != nil {
		return err
	}

	f, err := os.CreateTemp("", "values-*.yaml")
	if err != nil {
		return err
	}
	defer func() {
		f.Close()
		os.Remove(f.Name())
	}()

	if _, err := f.Write(valuesYAML); err != nil {
		return err
	}

	return executeHelmTemplate(pluginPreset, pluginDefinition, f.Name())
}

func executeHelmTemplate(pluginPreset *greenhousev1alpha1.PluginPreset, pluginDefinition *greenhousev1alpha1.ClusterPluginDefinition, valuesFile string) error {
	chartRef := pluginDefinition.Spec.HelmChart

	var args []string
	if strings.HasPrefix(chartRef.Repository, "oci://") {
		args = []string{
			"template",
			pluginPreset.Name,
			fmt.Sprintf("%s/%s", chartRef.Repository, chartRef.Name),
			"--namespace", pluginPreset.Spec.Plugin.ReleaseNamespace,
			"--values", valuesFile,
			"--version", chartRef.Version,
		}
	} else {
		args = []string{
			"template",
			pluginPreset.Name,
			chartRef.Name,
			"--repo", chartRef.Repository,
			"--version", chartRef.Version,
			"--namespace", pluginPreset.Spec.Plugin.ReleaseNamespace,
			"--values", valuesFile,
		}
	}

	cmd := exec.CommandContext(context.Background(), "helm", args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("helm template failed: %w\nCommand: helm %s\nOutput: %s", err, strings.Join(args, " "), string(output))
	}

	fmt.Print(string(output))
	return nil
}
