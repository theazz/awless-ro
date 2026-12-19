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

package console

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/fatih/color"
	"github.com/olekukonko/tablewriter"
	"github.com/theazz/awless-ro/cloud"
	"github.com/theazz/awless-ro/cloud/match"
	"github.com/theazz/awless-ro/cloud/rdf"
	"github.com/theazz/awless-ro/graph"
)

type Displayer interface {
	Print(io.Writer) error
}

type sorter interface {
	sort(table)
	columns() []int
	symbol() string
}

type Builder struct {
	filters           []string
	tagFilters        []string
	tagKeyFilters     []string
	tagValueFilters   []string
	columnDefinitions []ColumnDefinition
	format            string
	rdfType           string
	sort              []int
	reverseSort       bool
	maxwidth          int
	dataSource        interface{}
	root              cloud.Resource
	noHeaders         bool
	idsOnly           bool
}

func (b *Builder) SetSource(i interface{}) *Builder {
	b.dataSource = i
	return b
}

func (b *Builder) buildQuery() (cloud.Query, error) {
	var matchers []cloud.Matcher
	for _, f := range b.filters {
		// match.ParseFilter tells `key=value` (substring) from `key==value`
		// (whole value) apart. Splitting on the first "=" here instead would
		// read `state==Active` as the value "=Active".
		if parsed, ok := match.ParseFilter(f); ok {
			name, val := strings.TrimSpace(strings.Title(parsed.Key)), strings.TrimSpace(parsed.Value)
			key := ColumnDefinitions(b.columnDefinitions).resolveKey(name)
			// Not a printed column: resolve it as --columns does, the type's column
			// definitions first and then any known property, so the two flags accept
			// the same names whichever columns are printed.
			if key == "" {
				key = ColumnDefinitions(DefaultsColumnDefinitions[b.rdfType]).resolveKey(name)
			}
			if key == "" {
				prop := canonicalPropertyName(name)
				if _, known := rdf.Labels[prop]; known {
					key = prop
				}
			}

			if key != "" {
				matchers = append(matchers, match.PropertyFilter(key, val, parsed.Exact))
			} else {
				var allowed []string
				for _, h := range b.columnDefinitions {
					allowed = append(allowed, h.propKey())
				}
				return cloud.Query{}, fmt.Errorf("Invalid filter key '%s'. Expecting any of: %s, or any other known property name. (Note: filter keys/values are case insensitive)", name, strings.Join(allowed, ", "))
			}
		}
	}

	for _, f := range b.tagFilters {
		splits := strings.SplitN(f, "=", 2)
		if len(splits) == 2 {
			key, val := strings.TrimSpace(splits[0]), strings.TrimSpace(splits[1])
			matchers = append(matchers, match.Tag(key, val))
		}
	}

	for _, k := range b.tagKeyFilters {
		matchers = append(matchers, match.TagKey(k))
	}

	for _, v := range b.tagValueFilters {
		matchers = append(matchers, match.TagValue(v))
	}
	q := cloud.NewQuery(b.rdfType)
	if len(matchers) > 0 {
		q = cloud.NewQuery(b.rdfType).Match(match.And(matchers...))
	}

	return q, nil
}

func (b *Builder) Build() (Displayer, error) {
	base := fromGraphDisplayer{sorter: &defaultSorter{sortBy: b.sort, descending: b.reverseSort}, rdfType: b.rdfType, columnDefinitions: b.columnDefinitions, maxwidth: b.maxwidth, noHeaders: b.noHeaders, idsOnly: b.idsOnly}

	switch b.dataSource.(type) {
	case cloud.GraphAPI:
		if b.rdfType == "" {
			gph := b.dataSource.(cloud.GraphAPI)
			switch b.format {
			case "table":
				dis := &multiResourcesTableDisplayer{base}
				dis.setGraph(gph)
				return dis, nil
			case "json":
				dis := &multiResourcesJSONDisplayer{base}
				dis.setGraph(gph)
				return dis, nil
			case "porcelain":
				dis := &porcelainDisplayer{base}
				dis.setGraph(gph)
				return dis, nil
			default:
				fmt.Fprintf(os.Stderr, "unknown format '%s', display as 'table'\n", b.format)
				dis := &multiResourcesTableDisplayer{base}
				dis.setGraph(gph)
				return dis, nil
			}
		}

		filteredGraph := b.dataSource.(cloud.GraphAPI)
		q, err := b.buildQuery()
		if err != nil {
			return nil, err
		}
		if filteredGraph, err = filteredGraph.FilterGraph(q); err != nil {
			return nil, err
		}

		switch b.format {
		case "csv":
			dis := &csvDisplayer{base}
			dis.setGraph(filteredGraph)
			return dis, nil
		case "tsv":
			dis := &tsvDisplayer{base}
			dis.setGraph(filteredGraph)
			return dis, nil
		case "json":
			dis := &jsonDisplayer{base}
			dis.setGraph(filteredGraph)
			return dis, nil
		case "porcelain":
			dis := &porcelainDisplayer{base}
			dis.setGraph(filteredGraph)
			return dis, nil
		case "table":
			dis := &tableDisplayer{base}
			dis.setGraph(filteredGraph)
			return dis, nil
		default:
			fmt.Fprintf(os.Stderr, "unknown format '%s', display as 'table'\n", b.format)
			dis := &tableDisplayer{base}
			dis.setGraph(filteredGraph)
			return dis, nil
		}
	case cloud.Resource:
		dis := &tableResourceDisplayer{columnDefinitions: b.columnDefinitions, maxwidth: b.maxwidth}
		dis.SetResource(b.dataSource.(cloud.Resource))
		return dis, nil
	case *graph.Diff:
		base := fromDiffDisplayer{root: b.root}
		switch b.format {
		case "tree":
			dis := &diffTreeDisplayer{&base}
			dis.SetDiff(b.dataSource.(*graph.Diff))
			return dis, nil
		case "table":
			dis := &diffTableDisplayer{&base}
			dis.SetDiff(b.dataSource.(*graph.Diff))
			return dis, nil
		default:
			fmt.Fprintf(os.Stderr, "unknown format '%s', display as 'tree'\n", b.format)
			dis := &diffTreeDisplayer{&base}
			dis.SetDiff(b.dataSource.(*graph.Diff))
			return dis, nil
		}
	}

	return nil, nil
}

type optsFn func(b *Builder) *Builder

func BuildOptions(opts ...optsFn) *Builder {
	b := &Builder{}

	b.sort = []int{0}
	b.format = "table"

	for _, fn := range opts {
		fn(b)
	}

	if len(b.columnDefinitions) == 0 {
		b.columnDefinitions = DefaultsColumnDefinitions[b.rdfType]
	}

	return b
}

func WithFormat(format string) optsFn {
	return func(b *Builder) *Builder {
		b.format = format
		return b
	}
}

func WithColumns(properties []string) optsFn {
	return func(b *Builder) *Builder {
		if len(properties) == 0 {
			properties = ColumnsInListing[b.rdfType]
		}
		var columns []ColumnDefinition
		for _, p := range properties {
			var found bool
			for _, definition := range DefaultsColumnDefinitions[b.rdfType] {
				if strings.EqualFold(p, definition.propKey()) || strings.EqualFold(p, definition.title()) {
					found = true
					columns = append(columns, definition)
					continue
				}
			}
			if !found {
				columns = append(columns, StringColumnDefinition{Prop: canonicalPropertyName(p)})
			}
		}
		b.columnDefinitions = columns
		return b
	}
}

// canonicalPropertyName maps what a user typed to the property name resources
// actually carry, matching case insensitively the way the declared columns above do.
//
// A column naming no declared column is read as a property name, which is the only
// way to reach the many properties no listing declares a column for — an instance's
// Architecture or Lifecycle, say. That lookup is case sensitive, and the name used to
// be guessed with strings.Title: "id" became "Id", and the property is "ID", so
// `--columns id` produced a blank column. Per-type listings hid it, because there ID
// is a declared column and never reaches this path; `list infra --columns id,name`
// printed nothing but names.
//
// rdf.Labels is keyed by the canonical names, and is generated from the same
// definitions the fetchers fill in, so it cannot drift from what resources hold.
func canonicalPropertyName(requested string) string {
	for label := range rdf.Labels {
		if strings.EqualFold(requested, label) {
			return label
		}
	}
	// Not a known property. Left exactly as typed: it may be something only some
	// resources carry, and altering it could only turn a name that would have
	// matched into one that cannot.
	return requested
}

func WithColumnDefinitions(definitions []ColumnDefinition) optsFn {
	return func(b *Builder) *Builder {
		b.columnDefinitions = definitions
		return b
	}
}

func WithFilters(fs []string) optsFn {
	return func(b *Builder) *Builder {
		b.filters = fs
		return b
	}
}

func WithTagFilters(fs []string) optsFn {
	return func(b *Builder) *Builder {
		b.tagFilters = fs
		return b
	}
}

func WithTagKeyFilters(fs []string) optsFn {
	return func(b *Builder) *Builder {
		b.tagKeyFilters = fs
		return b
	}
}

func WithTagValueFilters(fs []string) optsFn {
	return func(b *Builder) *Builder {
		b.tagValueFilters = fs
		return b
	}
}

// WithIDsOnly reduces the output to one id per line.
//
// It used to emit the name as well, on its own line, interleaved with the ids. The
// flag is called --ids and documented "List only ids", and its whole point is being
// read by something other than a person — it forces the porcelain format — so a name
// in that stream is a value a script will use as an id and fail on. The one caller
// that wanted both was the shell completion, which now asks for both by name.
//
// With --format json the format is kept, and the ids come out as a JSON array: a
// program that asked for JSON should not have to parse lines instead.
func WithIDsOnly(only bool) optsFn {
	return func(b *Builder) *Builder {
		if only {
			b.columnDefinitions = []ColumnDefinition{
				&StringColumnDefinition{Prop: "ID"},
			}
			b.idsOnly = true
			if b.format != "json" {
				b.format = "porcelain"
			}
		}

		return b
	}
}

func WithSortBy(sortingBy ...string) optsFn {
	return func(b *Builder) *Builder {
		indexes, err := resolveSortIndexes(b.columnDefinitions, sortingBy...)
		if err != nil {
			fmt.Fprint(os.Stderr, err, "\n")
		}

		b.sort = indexes

		return b
	}
}

func WithReverseSort(r bool) optsFn {
	return func(b *Builder) *Builder {
		b.reverseSort = r
		return b
	}
}

func WithMaxWidth(maxwidth int) optsFn {
	return func(b *Builder) *Builder {
		b.maxwidth = maxwidth
		return b
	}
}

func WithRdfType(rdfType string) optsFn {
	return func(b *Builder) *Builder {
		b.rdfType = rdfType
		return b
	}
}

func WithRootNode(root cloud.Resource) optsFn {
	return func(b *Builder) *Builder {
		b.root = root
		return b
	}
}

func WithNoHeaders(nh bool) optsFn {
	return func(b *Builder) *Builder {
		b.noHeaders = nh
		return b
	}
}

type table [][]interface{}

type fromGraphDisplayer struct {
	sorter
	g                 cloud.GraphAPI
	rdfType           string
	columnDefinitions []ColumnDefinition
	maxwidth          int
	noHeaders         bool
	idsOnly           bool
}

func (d *fromGraphDisplayer) setGraph(g cloud.GraphAPI) {
	d.g = g
}

type csvDisplayer struct {
	fromGraphDisplayer
}

func (d *csvDisplayer) Print(w io.Writer) error {
	resources, err := d.g.Find(cloud.NewQuery(d.rdfType))
	if err != nil {
		return err
	}

	if len(d.columnDefinitions) == 0 {
		return nil
	}

	values := make(table, len(resources))
	for i, res := range resources {
		if v := values[i]; v == nil {
			values[i] = make([]interface{}, len(d.columnDefinitions))
		}
		for j, h := range d.columnDefinitions {
			values[i][j] = res.Properties()[h.propKey()]
		}
	}

	d.sorter.sort(values)

	var buff bytes.Buffer

	var head []string
	for _, h := range d.columnDefinitions {
		head = append(head, h.title())
	}

	if !d.noHeaders {
		buff.WriteString(strings.Join(head, ",") + "\n")
	}

	for i := range values {
		var props []string
		for j, h := range d.columnDefinitions {
			val := h.format(values[i][j])
			if strings.ContainsAny(val, ",\n\"") {
				val = strings.Replace(val, "\"", "\"\"", -1) // Replace " in val by "" (cf https://tools.ietf.org/html/rfc4180)
				val = "\"" + val + "\""
			}
			props = append(props, val)
		}
		buff.WriteString(strings.Join(props, ",") + "\n")
	}

	_, err = w.Write(buff.Bytes())
	return err
}

type tsvDisplayer struct {
	fromGraphDisplayer
}

func (d *tsvDisplayer) Print(w io.Writer) error {
	color.NoColor = true // as default tabwriter does not play nice with the color library

	resources, err := d.g.Find(cloud.NewQuery(d.rdfType))
	if err != nil {
		return err
	}

	if len(d.columnDefinitions) == 0 {
		return nil
	}

	values := make(table, len(resources))
	for i, res := range resources {
		if v := values[i]; v == nil {
			values[i] = make([]interface{}, len(d.columnDefinitions))
		}
		for j, h := range d.columnDefinitions {
			values[i][j] = res.Properties()[h.propKey()]
		}
	}

	d.sorter.sort(values)

	var head []string
	for _, h := range d.columnDefinitions {
		head = append(head, h.title())
	}

	if !d.noHeaders {
		fmt.Fprintln(w, strings.Join(head, "\t"))
	}

	for i := range values {
		var props []string
		for j, h := range d.columnDefinitions {
			props = append(props, h.format(values[i][j]))
		}
		fmt.Fprintln(w, strings.Join(props, "\t"))
	}

	return nil
}

type jsonDisplayer struct {
	fromGraphDisplayer
}

func (d *jsonDisplayer) Print(w io.Writer) error {
	resources, err := d.g.Find(cloud.NewQuery(d.rdfType))
	if err != nil {
		return err
	}

	sort.Slice(resources, func(i, j int) bool { return resources[i].Id() < resources[j].Id() })

	enc := json.NewEncoder(w)
	enc.SetIndent("", " ")

	// --ids asks for ids and nothing else. In JSON that is an array of strings
	// rather than the bare lines porcelain prints.
	if d.idsOnly {
		ids := make([]string, 0, len(resources))
		for _, res := range resources {
			ids = append(ids, res.Id())
		}
		return enc.Encode(ids)
	}

	// Allocated rather than declared, so that no result is [] and not null: a
	// program reading the output can then treat every answer as a list.
	props := make([]map[string]interface{}, 0, len(resources))
	for _, res := range resources {
		props = append(props, JSONProperties(res))
	}

	return enc.Encode(props)
}

type tableDisplayer struct {
	fromGraphDisplayer
}

func (d *tableDisplayer) Print(w io.Writer) error {
	resources, err := d.g.Find(cloud.NewQuery(d.rdfType))
	if err != nil {
		return err
	}
	if len(resources) == 0 {
		w.Write([]byte("No results found.\n"))
		return nil
	}
	if len(d.columnDefinitions) == 0 {
		w.Write([]byte("No columns to display.\n"))
		return nil
	}

	values := make(table, len(resources))
	for i, res := range resources {
		if v := values[i]; v == nil {
			values[i] = make([]interface{}, len(d.columnDefinitions))
		}
		for j, h := range d.columnDefinitions {
			values[i][j] = res.Properties()[h.propKey()]
		}
	}

	d.sorter.sort(values)
	markColumnAsc := -1
	if len(d.sorter.columns()) > 0 {
		markColumnAsc = d.sorter.columns()[0]
	}

	// Every cell is formatted once, measured, and only then laid out: the widths
	// depend on the content and on d.maxwidth alone (<= 0: no limit).
	headers := make([]string, len(d.columnDefinitions))
	natural := make([]int, len(d.columnDefinitions))
	for j, h := range d.columnDefinitions {
		var symbol string
		if markColumnAsc == j {
			symbol = d.sorter.symbol()
		}
		headers[j] = h.title(symbol)
		if !d.noHeaders {
			natural[j] = cellWidth(headers[j])
		}
	}
	cells := make([][]string, len(values))
	for i := range values {
		cells[i] = make([]string, len(d.columnDefinitions))
		for j, h := range d.columnDefinitions {
			cells[i][j] = h.format(values[i][j])
			natural[j] = max(natural[j], cellWidth(cells[i][j]))
		}
	}

	widths := columnWidths(natural, d.maxwidth, true)
	columnsToDisplay := d.columnDefinitions[:len(widths)]

	table := tablewriter.NewWriter(w)
	table.SetBorders(tablewriter.Border{Left: true, Top: false, Right: true, Bottom: false})
	table.SetCenterSeparator("|")
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	// All wrapping is wrapCell's; tablewriter's own would rewrap at its default width.
	table.SetAutoWrapText(false)
	if !d.noHeaders {
		displayHeaders := make([]string, len(widths))
		for j := range widths {
			displayHeaders[j] = wrapCell(headers[j], widths[j])
		}
		table.SetHeader(displayHeaders)
	}

	for i := range cells {
		props := make([]string, len(widths))
		for j := range widths {
			props[j] = wrapCell(cells[i][j], widths[j])
		}
		table.Append(props)
	}

	table.Render()
	if len(columnsToDisplay) < len(d.columnDefinitions) {
		var hiddenColumns []string
		for i := len(columnsToDisplay); i < len(d.columnDefinitions); i++ {
			hiddenColumns = append(hiddenColumns, "'"+d.columnDefinitions[i].title()+"'")
		}
		if len(hiddenColumns) == 1 {
			fmt.Fprint(w, color.New(color.FgRed).SprintfFunc()("Column truncated to fit terminal: %s\n", hiddenColumns[0]))
		} else {
			fmt.Fprint(w, color.New(color.FgRed).SprintfFunc()("Columns truncated to fit terminal: %s\n", strings.Join(hiddenColumns, ", ")))
		}
	}
	return nil
}

type porcelainDisplayer struct {
	fromGraphDisplayer
}

func (d *porcelainDisplayer) Print(w io.Writer) error {
	var types []string

	if d.rdfType == "" {
		for t := range DefaultsColumnDefinitions {
			types = append(types, t)
		}
	} else {
		types = append(types, d.rdfType)
	}

	// Listing a whole service rather than one resource type arrives here with no
	// columns at all: the columns are chosen per type, and there is no single type.
	// That produced rows of width zero, and `list infra --format porcelain` then
	// crashed in the sorter with an index out of range. Ids are what porcelain is
	// for, so that is the column.
	columns := d.columnDefinitions
	if len(columns) == 0 {
		columns = []ColumnDefinition{&StringColumnDefinition{Prop: "ID"}}
	}

	var values table
	for _, t := range types {
		resources, err := d.g.Find(cloud.NewQuery(t))
		if err != nil {
			return err
		}

		for _, res := range resources {
			var row = make([]interface{}, len(columns))
			for j, h := range columns {
				row[j] = res.Properties()[h.propKey()]
			}
			values = append(values, row)
		}
	}

	d.sorter.sort(values)

	var lines []string

	for i := range values {
		for j := range columns {
			v := values[i][j]
			if v != nil {
				val := fmt.Sprint(v)
				if val != "" {
					lines = append(lines, val)
				}
			}

		}
	}

	_, err := w.Write([]byte(strings.Join(lines, "\n")))
	return err
}

type multiResourcesTableDisplayer struct {
	fromGraphDisplayer
}

func (d *multiResourcesTableDisplayer) Print(w io.Writer) error {
	var values table

	for t, propDefs := range DefaultsColumnDefinitions {
		resources, err := d.g.Find(cloud.NewQuery(t))
		if err != nil {
			return err
		}
		for _, res := range resources {
			for prop, val := range res.Properties() {
				var header ColumnDefinition
				for _, h := range propDefs {
					if h.propKey() == prop {
						header = h
					}
				}
				if header == nil {
					header = &StringColumnDefinition{Prop: prop}
				}
				var row [4]interface{}
				row[0] = t
				row[1] = nameOrID(res)
				row[2] = header.title()
				if withheldProperties[prop] {
					row[3] = withheldNotice(prop, val)
				} else {
					row[3] = header.format(val)
				}
				values = append(values, row[:])
			}
		}
	}

	ds := defaultSorter{sortBy: []int{0, 1, 2, 3}}
	ds.sort(values)

	headers := []string{"Type" + ds.symbol(), "Name/Id", "Property", "Value"}
	natural := make([]int, len(headers))
	for j, h := range headers {
		natural[j] = cellWidth(h)
	}
	rows := make([][]string, len(values))
	for i := range values {
		rows[i] = make([]string, len(values[i]))
		for j := range values[i] {
			rows[i][j] = fmt.Sprint(values[i][j])
			natural[j] = max(natural[j], cellWidth(rows[i][j]))
		}
	}
	// Every column is needed to read a row, so none is dropped.
	widths := columnWidths(natural, d.maxwidth, false)

	table := tablewriter.NewWriter(w)
	table.SetAutoMergeCells(true)
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	table.SetAutoWrapText(false)
	table.SetBorders(tablewriter.Border{Left: true, Top: false, Right: true, Bottom: false})
	table.SetCenterSeparator("|")
	for j := range headers {
		headers[j] = wrapCell(headers[j], widths[j])
	}
	table.SetHeader(headers)

	for _, row := range rows {
		for j := range row {
			row[j] = wrapCell(row[j], widths[j])
		}
		table.Append(row)
	}

	table.Render()

	return nil
}

type multiResourcesJSONDisplayer struct {
	fromGraphDisplayer
}

func (d *multiResourcesJSONDisplayer) Print(w io.Writer) error {
	var resources []cloud.Resource
	var err error

	all := make(map[string]interface{})
	for t := range DefaultsColumnDefinitions {
		resources, err = d.g.Find(cloud.NewQuery(t))
		if err != nil {
			return err
		}
		if len(resources) == 0 {
			continue
		}
		// In id order, as for a single type, so that two runs over the same graph
		// print the same thing.
		sort.Slice(resources, func(i, j int) bool { return resources[i].Id() < resources[j].Id() })
		// --ids: the ids of each type, keyed the same way.
		if d.idsOnly {
			ids := make([]string, 0, len(resources))
			for _, res := range resources {
				ids = append(ids, res.Id())
			}
			all[cloud.PluralizeResource(t)] = ids
			continue
		}
		var props []map[string]interface{}
		for _, res := range resources {
			props = append(props, JSONProperties(res))
		}
		all[cloud.PluralizeResource(t)] = props
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", " ")

	return enc.Encode(all)
}

type fromDiffDisplayer struct {
	root cloud.Resource
	diff *graph.Diff
}

func (d *fromDiffDisplayer) SetDiff(diff *graph.Diff) {
	d.diff = diff
}

type diffTableDisplayer struct {
	*fromDiffDisplayer
}

func (d *diffTableDisplayer) Print(w io.Writer) error {
	var values table

	fromCommons := make(map[string]cloud.Resource)
	toCommons := make(map[string]cloud.Resource)
	each := func(res *graph.Resource, distance int) error {
		diff, _ := res.Meta("diff")
		switch diff {
		case "extra":
			values = append(values, []interface{}{
				res.Type(), color.New(color.FgRed).SprintFunc()("- " + nameOrID(res)), "", "",
			})
		default:
			fromCommons[res.Id()] = res
		}
		return nil
	}
	err := d.diff.FromGraph().Accept(&graph.ChildrenVisitor{From: d.root.(*graph.Resource), Each: each})
	if err != nil {
		return err
	}

	each = func(res *graph.Resource, distance int) error {
		meta, _ := res.Meta("diff")
		switch meta {
		case "extra":
			values = append(values, []interface{}{
				res.Type(), color.New(color.FgGreen).SprintFunc()("+ " + nameOrID(res)), "", "",
			})
		default:
			toCommons[res.Id()] = res
		}
		return nil
	}
	err = d.diff.ToGraph().Accept(&graph.ChildrenVisitor{From: d.root.(*graph.Resource), Each: each})
	if err != nil {
		return err
	}

	for _, common := range fromCommons {
		resType := common.Type()
		naming := nameOrID(common)

		if rem, ok := toCommons[common.Id()]; ok {
			added := graph.Subtract(rem.Properties(), common.Properties())
			for k, v := range added {
				values = append(values, []interface{}{
					resType, naming, k, color.New(color.FgGreen).SprintFunc()("+ " + fmt.Sprint(v)),
				})
			}

			deleted := graph.Subtract(common.Properties(), rem.Properties())
			for k, v := range deleted {
				values = append(values, []interface{}{
					resType, naming, k, color.New(color.FgRed).SprintFunc()("- " + fmt.Sprint(v)),
				})
			}
		}
	}

	ds := defaultSorter{sortBy: []int{0, 1, 2, 3}}
	ds.sort(values)

	table := tablewriter.NewWriter(w)
	table.SetAutoMergeCells(true)
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	table.SetBorders(tablewriter.Border{Left: true, Top: false, Right: true, Bottom: false})
	table.SetCenterSeparator("|")
	table.SetHeader([]string{"Type" + ds.symbol(), "Name/Id", "Property", "Value"})

	for i := range values {
		row := make([]string, len(values[i]))
		for j := range values[i] {
			row[j] = fmt.Sprint(values[i][j])
		}
		table.Append(row)
	}

	table.Render()
	return nil
}

type diffTreeDisplayer struct {
	*fromDiffDisplayer
}

func (d *diffTreeDisplayer) Print(w io.Writer) error {
	g := graph.NewGraph()

	each := func(res *graph.Resource, distance int) error {
		meta, _ := res.Meta("diff")
		switch meta {
		case "extra", "missing":
			var parents []*graph.Resource
			err := d.diff.MergedGraph().Accept(&graph.ParentsVisitor{From: res, Each: graph.VisitorCollectFunc(&parents)})
			if err != nil {
				return err
			}
			if err := g.AddResource(res); err != nil {
				return err
			}
			previous := res
			for _, parent := range parents {
				if err := g.AddResource(parent); err != nil {
					return err
				}
				if err := g.AddParentRelation(parent, previous); err != nil {
					return err
				}
				previous = parent
			}
		}
		return nil
	}

	err := d.diff.MergedGraph().Accept(&graph.ChildrenVisitor{From: d.root.(*graph.Resource), Each: each, IncludeFrom: true})
	if err != nil {
		return err
	}

	each = func(res *graph.Resource, distance int) error {
		tabs := strings.Repeat("\t", distance)
		diffMeta, _ := res.Meta("diff")
		switch diffMeta {
		case "extra":
			color.Set(color.FgGreen)
			fmt.Fprintf(w, "+%s%s, %s\n", tabs, res.Type(), res.Id())
			color.Unset()
		case "missing":
			color.Set(color.FgRed)
			fmt.Fprintf(w, "-%s%s, %s\n", tabs, res.Type(), res.Id())
			color.Unset()
		default:
			fmt.Fprintf(w, "%s%s, %s\n", tabs, res.Type(), res.Id())
		}
		return nil
	}

	err = g.Accept(&graph.ChildrenVisitor{From: d.root.(*graph.Resource), Each: each, IncludeFrom: true})
	if err != nil {
		return err
	}

	return nil
}

type defaultSorter struct {
	sortBy     []int
	descending bool
}

func (d *defaultSorter) sort(lines table) {
	// The sort column defaults to 0 and the rows are built by each displayer, so a
	// displayer producing narrower rows than the sorter expects used to take the
	// process down with an index out of range. A row too short to have the column
	// simply has no value for it, which is what nil means here everywhere else.
	cell := func(i, col int) interface{} {
		if col >= len(lines[i]) {
			return nil
		}
		return lines[i][col]
	}

	compare := func(i, j int) bool {
		for _, col := range d.sortBy {
			a, b := cell(i, col), cell(j, col)
			if reflect.DeepEqual(a, b) {
				continue
			}
			return valueLowerOrEqual(a, b)
		}
		return false
	}
	if d.descending {
		// Descending is the same comparison with the operands swapped.
		asc := compare
		compare = func(i, j int) bool { return asc(j, i) }
	}

	sort.Slice(lines, compare)
}

func (d *defaultSorter) columns() []int {
	return d.sortBy
}

func (d *defaultSorter) symbol() string {
	if d.descending {
		return " ▼"
	}
	return " ▲"
}

// valueLowerOrEqual reports whether a sorts at or before b. defaultSorter.sort
// skips reflect.DeepEqual pairs before calling it, so on the pairs it does see
// the result must be a strict weak ordering: never true in both directions, and
// transitive. --reverse swaps the operands rather than negating the result, so
// the same holds descending.
func valueLowerOrEqual(a, b interface{}) bool {
	if a == nil && b == nil {
		return true
	}
	if aTyp, bTyp := reflect.TypeOf(a), reflect.TypeOf(b); aTyp != nil &&
		aTyp.Comparable() && bTyp != nil && bTyp.Comparable() && a == b {
		return true
	}
	if a == nil {
		return true
	}
	if b == nil {
		return false
	}
	if reflect.TypeOf(a) != reflect.TypeOf(b) {
		// Mismatched types for the same column should not happen, but this is a
		// read-only inspection CLI: fall back to a strict order instead of
		// panicking on data we don't control. a and b are of different types,
		// so they are never equal here.
		return fallbackLess(a, b)
	}
	switch a.(type) {
	case int:
		aa := a.(int)
		bb := b.(int)
		return aa <= bb
	case float64:
		aa := a.(float64)
		bb := b.(float64)
		if math.IsNaN(aa) || math.IsNaN(bb) {
			// NaN compares false against everything, which would make it
			// equivalent to both 1 and 2 while 1 < 2. Sort NaN first instead,
			// and never report one NaN lower than another.
			return math.IsNaN(aa) && !math.IsNaN(bb)
		}
		return aa <= bb
	case string:
		aa := a.(string)
		bb := b.(string)
		return aa <= bb
	case time.Time:
		aa := a.(time.Time)
		bb := b.(time.Time)
		return aa.After(bb)
	case bool:
		aa := a.(bool)
		bb := b.(bool)
		// false before true, so unchecked/disabled rows sort ahead of checked/enabled ones.
		return !aa || bb
	default:
		// []string and []int land here, and so does any type this switch
		// doesn't know about: a read-only inspection CLI should not abort on a
		// column it cannot order naturally. Equal values keep the "or equal"
		// answer; distinct ones get the strict fallback order.
		return reflect.DeepEqual(a, b) || fallbackLess(a, b)
	}
}

// fallbackLess is a strict weak ordering over values the natural orders in
// valueLowerOrEqual do not cover. It compares, in turn:
//
//  1. the type key, so values of different types never interleave. Printed
//     forms disagree with the natural orders ("10" < "2" as text, 10 > 2 as
//     numbers), and mixing the two would allow 9 < 10 < "2" < 9. It also keeps
//     int(1) and string("1") apart although both print as "1";
//  2. the printed form, which is what the user sees in the column;
//  3. the Go-syntax form, which tells apart values that print identically:
//     []string{"a b"} and []string{"a", "b"} both print as [a b],
//     []string(nil) and []string{} both print as [], and two distinct types
//     sharing a type key (see typeOrderKey) may print the same value.
//
// Each step is a strict comparison of strings and the steps are applied
// lexicographically, so the result is never true in both directions and is
// transitive. Values identical on all three keys compare as neither lower,
// i.e. as equivalent. Pointer, func and chan values print as addresses, so
// their relative order is consistent within a run but not across runs; no
// graph literal has such a type.
func fallbackLess(a, b interface{}) bool {
	if aKey, bKey := typeOrderKey(a), typeOrderKey(b); aKey != bKey {
		return aKey < bKey
	}
	if aStr, bStr := fmt.Sprint(a), fmt.Sprint(b); aStr != bStr {
		return aStr < bStr
	}
	return fmt.Sprintf("%#v", a) < fmt.Sprintf("%#v", b)
}

// typeOrderKey identifies the dynamic type of v for ordering purposes: package
// path and name for a named type, the structural rendering for an unnamed one
// such as []string. It comes from the program's types, never from map iteration
// or input order. It is not unique: a type declared inside a function shares
// its package path and name with any same-named local type of that package,
// and unnamed types render package names rather than paths. fallbackLess breaks
// such ties on the values. The types valueLowerOrEqual orders naturally (int,
// float64, string, bool, time.Time) have keys no other type can produce, so a
// tie never mixes a natural order with the fallback one.
func typeOrderKey(v interface{}) string {
	t := reflect.TypeOf(v)
	if t == nil {
		return ""
	}
	if pkg := t.PkgPath(); pkg != "" {
		return pkg + "." + t.Name()
	}
	return t.String()
}

func resolveSortIndexes(headers []ColumnDefinition, sortingBy ...string) ([]int, error) {
	sortBy := []string{"id"}
	if len(sortingBy) > 0 {
		sortBy = sortingBy
	}

	normalized := make(map[string]int)
	for i, h := range headers {
		normalized[strings.ToLower(h.title())] = i
	}

	var ids []int
	for _, t := range sortBy {
		id, ok := normalized[strings.ToLower(t)]
		if !ok && strings.ToLower(t) != "id" {
			return ids, fmt.Errorf("Invalid column name '%s'", t)
		}
		ids = append(ids, id)
	}

	return ids, nil
}

func nameOrID(res cloud.Resource) string {
	if name, ok := res.Property("Name"); ok && name != "" {
		return fmt.Sprint(name)
	}
	if id, ok := res.Property("Id"); ok && id != "" {
		return fmt.Sprint(id)
	}
	return res.Id()
}
