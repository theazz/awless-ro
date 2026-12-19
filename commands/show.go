/*
Copyright 2017 WALLIX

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

package commands

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/theazz/awless-ro/aws/config"
	"github.com/theazz/awless-ro/aws/services"
	"github.com/theazz/awless-ro/cloud"
	"github.com/theazz/awless-ro/cloud/properties"
	"github.com/theazz/awless-ro/cloud/rdf"
	"github.com/theazz/awless-ro/config"
	"github.com/theazz/awless-ro/console"
	"github.com/theazz/awless-ro/logger"
	"github.com/theazz/awless-ro/sync"
)

var (
	listAllSiblingsFlag          bool
	noAliasFlag                  bool
	showPropertiesValuesOnlyFlag []string
)

func init() {
	RootCmd.AddCommand(showCmd)
	showCmd.Flags().BoolVar(&listAllSiblingsFlag, "siblings", false, "List all the resource's siblings")
	showCmd.Flags().BoolVar(&noAliasFlag, "no-alias", false, "Disable the resolution of ID to alias")
	showCmd.Flags().StringSliceVar(&showPropertiesValuesOnlyFlag, "values-for", []string{}, "Output values only for given properties keys")
	showCmd.Flags().Var(&maxWidthFlag, "max-width", maxWidthUsage)
}

var showCmd = &cobra.Command{
	Use:               "show REFERENCE",
	ValidArgsFunction: completeShowRef,
	Short:             "Show resources lineage and dependencies given a REFERENCE: name, id, arn, etc...",
	Example: `  awless-ro show i-8d43b21b            # show an instance via its ref
  awless-ro show AIDAJ3Z24GOKHTZO4OIX6 # show a user via its ref
  awless-ro show jsmith                # show a user via its ref,
  awless-ro show @jsmith               # forcing search by name`,
	PersistentPreRun:  applyHooks(initLoggerHook, initAwlessEnvHook, initCloudServicesHook, initSyncerHook, firstInstallDoneHook),
	PersistentPostRun: applyHooks(onVersionUpgrade, networkMonitorHook),

	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) < 1 {
			return errors.New("REFERENCE required. See examples.")
		}

		ref := args[0]
		notFound := fmt.Errorf("resource '%s' not found", deprefix(ref))

		if _, err := awsconfig.ParseRegion(ref); err == nil && ref != config.GetAWSRegion() {
			logger.Errorf("Cannot show region '%s' as you are in region '%s'", ref, config.GetAWSRegion())
			logger.Infof("Use `awless-ro show %s -r %s`", ref, ref)
			os.Exit(1)
		}

		var resource cloud.Resource
		var gph cloud.GraphAPI

		resource, gph = findResourceInLocalGraphs(ref)

		if resource == nil && localGlobalFlag {
			exitOn(decorateWithSuggestion(notFound, ref))
		} else if resource == nil {
			runFullSync()

			if resource, gph = findResourceInLocalGraphs(ref); resource == nil {
				exitOn(decorateWithSuggestion(notFound, ref))
			}
		}

		if !localGlobalFlag && config.GetAutosync() {
			var services []cloud.Service
			if resource.Type() == cloud.Region {
				services = append(services, cloud.AllServices()...)
			} else {
				srv, err := cloud.GetServiceForType(resource.Type())
				exitOn(err)
				services = append(services, srv)
			}

			logger.Verbosef("syncing services for %s type", resource.Type())
			if _, err := sync.DefaultSyncer.Sync(services...); err != nil {
				logger.Verbose(err)
			}
			resource, gph = findResourceInLocalGraphs(ref)
		}

		// Gone after the refresh (deleted meanwhile): said, rather than an exit 0
		// with nothing printed.
		if resource == nil {
			exitOn(decorateWithSuggestion(notFound, ref))
		}
		if len(showPropertiesValuesOnlyFlag) > 0 {
			showResourceValuesOnlyFor(resource, showPropertiesValuesOnlyFlag)
		} else {
			showResource(resource, gph)
		}

		return nil
	},
}

func showResourceValuesOnlyFor(resource cloud.Resource, propKeys []string) {
	var normalized []string
	for _, p := range propKeys {
		normalized = append(normalized, strings.ToLower(strings.Replace(p, " ", "", -1)))
	}

	valuesForKeys := map[string]string{}
	isIncluded := func(s string) (bool, string) {
		for _, n := range normalized {
			if n == strings.ToLower(s) {
				return true, n
			}
		}
		return false, ""
	}
	// In JSON the values keep their types and the keys their property names, so that
	// a date is a date and a list a list rather than their printed forms.
	jsonValues := map[string]interface{}{}
	for k, v := range console.JSONPropertiesWithheldToo(resource) {
		if ok, p := isIncluded(k); ok {
			valuesForKeys[p] = fmt.Sprint(v)
			jsonValues[k] = v
		}
	}

	var values []string
	for _, n := range normalized {
		if v, ok := valuesForKeys[n]; ok {
			values = append(values, v)
		}
	}

	if len(values) > 0 && jsonOutput() {
		printJSON(jsonValues)
	} else if len(values) > 0 {
		fmt.Println(strings.Join(values, ","))
	} else {
		exitOn(fmt.Errorf("no values for %q", propKeys))
	}
}

func showResource(resource cloud.Resource, gph cloud.GraphAPI) {
	if jsonOutput() {
		out, err := buildShowOutput(resource, gph, listAllSiblingsFlag)
		exitOn(err)
		printJSON(out)
		return
	}

	displayer, err := console.BuildOptions(
		console.WithColumnDefinitions(console.DefaultsColumnDefinitions[resource.Type()]),
		console.WithFormat(formatGlobalFlag),
		console.WithMaxWidth(tableMaxWidth()),
	).SetSource(resource).Build()
	exitOn(err)

	exitOn(displayer.Print(os.Stdout))

	parents, err := gph.ResourceRelations(resource, rdf.ParentOf, true)
	exitOn(err)

	var parentsW bytes.Buffer
	var count int
	for i := len(parents) - 1; i >= 0; i-- {
		if count == 0 {
			fmt.Fprintf(&parentsW, "%s\n", printResourceRef(parents[i]))
		} else {
			fmt.Fprintf(&parentsW, "%s↳ %s\n", strings.Repeat("\t", count), printResourceRef(parents[i]))
		}
		count++
	}

	var childrenW bytes.Buffer
	var hasChildren bool
	printWithTabs := func(r cloud.Resource, distance int) error {
		var tabs bytes.Buffer
		tabs.WriteString(strings.Repeat("\t", count))
		for i := 0; i < distance; i++ {
			tabs.WriteByte('\t')
		}

		display := printResourceRef(r)
		if r.Same(resource) {
			display = printResourceRef(resource, renderGreenFn)
		} else {
			hasChildren = true
		}
		fmt.Fprintf(&childrenW, "%s↳ %s\n", tabs.String(), display)
		return nil
	}
	err = gph.VisitRelations(resource, rdf.ChildrenOfRel, true, printWithTabs)
	exitOn(err)

	if len(parents) > 0 || hasChildren {
		fmt.Println(renderCyanBoldFn("\nLineage:"))
		fmt.Print(parentsW.String())
		fmt.Print(childrenW.String())
	}

	appliedOn, err := gph.ResourceRelations(resource, rdf.ApplyOn, false)
	exitOn(err)
	printResourceList(renderCyanBoldFn("Applied on"), appliedOn)

	dependingOn, err := gph.ResourceRelations(resource, rdf.DependingOnRel, false)
	exitOn(err)
	printResourceList(renderCyanBoldFn("Depending on"), dependingOn)

	siblings, err := gph.ResourceSiblings(resource)
	exitOn(err)
	printResourceList(renderCyanBoldFn("Siblings"), siblings, "display all with flag --siblings")
}

func runFullSync() {
	if !config.GetAutosync() {
		logger.Info("autosync disabled")
		return
	}

	logger.Infof("cannot find resource in existing data synced locally")
	logger.Infof("running sync for region '%s' and profile '%s'", config.GetAWSRegion(), config.GetAWSProfile())

	var services []cloud.Service
	for _, srv := range cloud.ServiceRegistry {
		services = append(services, srv)
	}

	if _, err := sync.DefaultSyncer.Sync(services...); err != nil {
		logger.Verbose(err)
	}
}

func findResourceInLocalGraphs(ref string) (cloud.Resource, cloud.GraphAPI) {
	g, resources, _ := resolveResourceFromRefInCurrentRegion(ref)
	switch len(resources) {
	case 0:
		return nil, nil
	case 1:
		return resources[0], g
	default:
		// Resources sharing an id cannot be told apart by any reference the user
		// could type, so suggesting `show <id>` for each of them is useless; show
		// one and name the others instead.
		if target, ok := chooseShowTarget(resources); ok {
			types := make([]string, 0, len(resources))
			for _, res := range resources {
				types = append(types, res.Type())
			}
			sort.Strings(types)
			logger.Warningf("%d resources share the id '%s' (%s); showing the %s. Properties both types declare may come from either; list them with `awless-ro list %s`",
				len(resources), target.Id(), strings.Join(types, ", "), target.Type(), cloud.PluralizeResource(target.Type()))
			return target, g
		}

		logger.Infof("%d resources found with name '%s' in region '%s' for profile '%s'. Show a specific resource with:", len(resources), deprefix(ref), config.GetAWSRegion(), config.GetAWSProfile())
		for _, res := range resources {
			var buf bytes.Buffer
			buf.WriteString(fmt.Sprintf("\t`awless-ro show %s` to show the %s", res.Id(), res.Type()))
			if state, ok := res.Properties()[properties.State].(string); ok {
				buf.WriteString(fmt.Sprintf(" (state: '%s')", state))
			}
			logger.Info(buf.String())
		}

		// Exiting 0 with nothing on stdout would hand a program reading JSON an
		// empty document; it gets a failure it can act on instead.
		if jsonOutput() {
			exitOn(fmt.Errorf("'%s' names %d resources: show one of them by id", deprefix(ref), len(resources)))
		}
		os.Exit(0)
	}

	return nil, nil
}

// chooseShowTarget decides what `show` does when a reference resolves to more than
// one resource. The rules are ordered:
//
//	len(resources) < 2 -> (nil, false). findResourceInLocalGraphs handles the
//	                     0- and 1-resource cases before it gets here; this is a
//	                     guard, not a path.
//	every Id equal     -> (sorted-by-(Id,Type)[0], true). Resources sharing an id
//	                     cannot be told apart by any reference the user could
//	                     type, so one is shown and the others named.
//	otherwise          -> (nil, false). Distinct ids are listed so the user can
//	                     pick, which is the pre-existing behaviour.
//
// The sort runs on a copy, so the answer does not depend on the order the graph
// happened to return.
func chooseShowTarget(resources []cloud.Resource) (cloud.Resource, bool) {
	if len(resources) < 2 {
		return nil, false
	}
	for _, res := range resources {
		if res.Id() != resources[0].Id() {
			return nil, false
		}
	}

	sorted := append([]cloud.Resource(nil), resources...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Id() != sorted[j].Id() {
			return sorted[i].Id() < sorted[j].Id()
		}
		return sorted[i].Type() < sorted[j].Type()
	})
	return sorted[0], true
}

func resolveResourceFromRefInCurrentRegion(ref string) (cloud.GraphAPI, []cloud.Resource, string) {
	g, err := sync.LoadLocalGraphs(config.GetAWSProfile(), config.GetAWSRegion())
	exitOn(err)
	return resolveResourceFromRef(g, ref)
}

func resolveResourceFromRefInAllLocalRegion(ref string) (cloud.GraphAPI, []cloud.Resource, string) {
	g, err := sync.LoadAllLocalGraphs(config.GetAWSProfile())
	exitOn(err)
	return resolveResourceFromRef(g, ref)
}

func resolveResourceFromRef(g cloud.GraphAPI, ref string) (cloud.GraphAPI, []cloud.Resource, string) {
	name := deprefix(ref)

	if strings.HasPrefix(ref, "@") {
		logger.Verbosef("prefixed with @: forcing research by name '%s'", name)
		rs, err := g.FindWithProperties(map[string]interface{}{properties.Name: name})
		exitOn(err)
		return g, rs, properties.Name
	}
	rs, err := g.FindWithProperties(map[string]interface{}{properties.ID: name})
	exitOn(err)

	if len(rs) > 0 {
		return g, rs, properties.ID
	}

	rs, err = g.FindWithProperties(map[string]interface{}{properties.Arn: name})
	exitOn(err)

	if len(rs) > 0 {
		return g, rs, properties.Arn
	}

	rs, err = g.FindWithProperties(map[string]interface{}{properties.Name: name})
	exitOn(err)

	return g, rs, properties.Name
}

func deprefix(s string) string {
	return strings.TrimPrefix(s, "@")
}

func decorateWithSuggestion(err error, ref string) error {
	buf := bytes.NewBufferString(fmt.Sprintf("%s in region '%s' for profile '%s'", err.Error(), config.GetAWSRegion(), config.GetAWSProfile()))
	g, resources, _ := resolveResourceFromRefInAllLocalRegion(ref)
	// One line per (id, region). A subject carrying two types resolves to one
	// resource per type, and the two lines differ only in the type they name while
	// the payload — the region and the command to run next — is identical; the
	// dropped type is named one step later by show's ambiguity warning. Keyed on
	// the pair rather than the id alone because the same id genuinely can be
	// synced in two regions and both of those lines are useful. The NUL separator
	// is the project's convention, for the same reason HashFields uses one.
	seen := make(map[string]bool)
	for _, res := range resources {
		parents, err := g.ResourceRelations(res, rdf.ParentOf, true)
		if err != nil {
			return err
		}
		for _, parent := range parents {
			if parent.Type() == cloud.Region {
				if seen[res.Id()+"\x00"+parent.Id()] {
					continue
				}
				seen[res.Id()+"\x00"+parent.Id()] = true
				buf.WriteString(fmt.Sprintf("\n\tfound previously synced under region '%s' as %s. Show it with `awless-ro show %s -r %s --local`", parent.Id(), res, res.Id(), parent.Id()))
			}
		}

	}
	// Found under another region: the region explains the miss, not sync.
	if len(seen) == 0 {
		if hint := syncOffHint(ref); hint != "" {
			buf.WriteString("\n\t" + hint)
		}
	}
	return errors.New(buf.String())
}

// syncOffHint explains a miss that sync being off could cause: `list` fetches with
// force and finds resources that `show`, which reads only the local graph, never
// sees. An ARN names its service, which narrows the answer; any other reference
// could belong to any service, so every service that is off is named. An ARN of a
// service serviceOfARN does not know gets no hint: the keys that are off say
// nothing about it.
func syncOffHint(ref string) string {
	if strings.HasPrefix(ref, "arn:") {
		service, ok := serviceOfARN(ref)
		if !ok {
			return ""
		}
		key, off := syncDisabledFor(service, "")
		if !off {
			return ""
		}
		types := awsservices.ResourceTypesPerServiceName()[service]
		if len(types) != 1 {
			return fmt.Sprintf("%s is off, so resources of this service are not in the local graph: `awless-ro config set %s true` then `awless-ro sync`, or `awless-ro list <type>`.", key, key)
		}
		plural := cloud.PluralizeResource(types[0])
		return fmt.Sprintf("%s is off, so %s are not in the local graph: `awless-ro config set %s true` then `awless-ro sync`, or `awless-ro list %s`.", key, plural, key, plural)
	}

	names := append([]string(nil), awsservices.ServiceNames...)
	sort.Strings(names)
	var keys []string
	for _, name := range names {
		if key, off := syncDisabledFor(name, ""); off {
			keys = append(keys, key)
		}
	}
	switch len(keys) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("%s is off, so resources of that service are not in the local graph: `awless-ro config set %s true` then `awless-ro sync`, or `awless-ro list <type>`.", keys[0], keys[0])
	}
	return fmt.Sprintf("%s are off, so resources of those services are not in the local graph: `awless-ro config set <key> true` then `awless-ro sync`, or `awless-ro list <type>`.", strings.Join(keys, ", "))
}

// serviceOfARN maps the service segment of an ARN to the awless service that syncs it.
// CloudWatch Logs is the one whose ARN segment ("logs") differs from its API name.
func serviceOfARN(ref string) (string, bool) {
	parts := strings.SplitN(ref, ":", 4)
	if len(parts) < 4 || parts[0] != "arn" {
		return "", false
	}
	if parts[2] == "logs" {
		parts[2] = "cloudwatchlogs"
	}
	service, ok := awsservices.ServicePerAPI[parts[2]]
	return service, ok
}

func printResourceList(title string, list []cloud.Resource, shortenListMsg ...string) {
	sort.Sort(byTypeAndString{list})
	all := cloud.Resources(list).Map(func(r cloud.Resource) string { return printResourceRef(r) })
	count := len(all)
	max := 3
	if count > 0 {
		if !listAllSiblingsFlag && len(shortenListMsg) > 0 && count > max {
			fmt.Printf("\n%s: %s, ... (%s)\n", title, strings.Join(all[0:max], ", "), shortenListMsg[0])
		} else {
			fmt.Printf("\n%s: %s\n", title, strings.Join(all, ", "))
		}
	}
}

func printResourceRef(r cloud.Resource, idRenderFunc ...func(a ...interface{}) string) string {
	render := fmt.Sprint
	if len(idRenderFunc) > 0 {
		render = idRenderFunc[0]
	}
	if noAliasFlag {
		return r.Format(render("%i") + "[" + color.New(color.FgBlue, color.Bold).SprintFunc()("%t") + "]")
	}
	return r.Format(render("%n") + "[" + color.New(color.FgBlue, color.Bold).SprintFunc()("%t") + "]")
}

type byTypeAndString struct {
	res []cloud.Resource
}

func (b byTypeAndString) Len() int { return len(b.res) }
func (b byTypeAndString) Swap(i, j int) {
	b.res[i], b.res[j] = b.res[j], b.res[i]
}
func (b byTypeAndString) Less(i, j int) bool {
	if b.res[i].Type() != b.res[j].Type() {
		return b.res[i].Type() < b.res[j].Type()
	}
	return b.res[i].String() <= b.res[j].String()
}
