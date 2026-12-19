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
	"fmt"
	"io"

	"github.com/olekukonko/tablewriter"
	"github.com/theazz/awless-ro/cloud"
	"github.com/theazz/awless-ro/cloud/properties"
)

type tableResourceDisplayer struct {
	maxwidth          int
	r                 cloud.Resource
	columnDefinitions []ColumnDefinition
}

// withheldProperties lists properties whose value is not printed when a resource is
// shown or listed, in a table or in JSON.
//
// UserData is a launch configuration's bootstrap script, and bootstrap scripts are a
// standard place to find tokens, registry credentials and database passwords. Printing
// one unasked puts it on screen, into the scrollback and into whatever recorded the
// session. It is also base64 and frequently kilobytes long, so it wrecks a two-column
// table either way.
//
// Nothing is hidden from a request that names the property: `show --values-for
// UserData` prints it in full, and it is stored in the graph as before. The point is
// only that showing a resource should not spray a secret.
//
// JSON follows the same rule (JSONProperties): it is what a program, or an LLM behind
// an MCP server, reads, and a secret in its input is no better than one on screen.
// So does the per-service table (`list infra`), which prints every property of every
// resource rather than a chosen set of columns.
var withheldProperties = map[string]bool{
	properties.UserData: true,
}

func withheldNotice(prop string, value interface{}) string {
	return fmt.Sprintf("<%d bytes withheld, see `--values-for %s`>", len(fmt.Sprint(value)), prop)
}

func (d *tableResourceDisplayer) Print(w io.Writer) error {
	values := make(table, len(d.r.Properties()))

	i := 0
	for prop, val := range d.r.Properties() {
		var header ColumnDefinition
		for _, h := range d.columnDefinitions {
			if h.propKey() == prop {
				header = h
			}
		}
		if header == nil {
			header = &StringColumnDefinition{Prop: prop}
		}

		if v := values[i]; v == nil {
			values[i] = make([]interface{}, 2)
		}
		values[i][0] = header.title()
		if withheldProperties[prop] {
			values[i][1] = withheldNotice(prop, val)
		} else {
			values[i][1] = header.format(val)
		}
		i++
	}

	ds := defaultSorter{sortBy: []int{0}}
	ds.sort(values)

	headers := []string{"Property" + ds.symbol(), "Value"}
	natural := []int{cellWidth(headers[0]), cellWidth(headers[1])}
	var rows [][]string
	for i := range values {
		if val := fmt.Sprint(values[i][1]); val != "" {
			row := []string{fmt.Sprint(values[i][0]), val}
			for j := range row {
				natural[j] = max(natural[j], cellWidth(row[j]))
			}
			rows = append(rows, row)
		}
	}
	// The value column takes whatever the property names leave; a property table
	// has two columns and needs both, so nothing is dropped.
	widths := columnWidths(natural, d.maxwidth, false)

	table := tablewriter.NewWriter(w)
	table.SetBorders(tablewriter.Border{Left: true, Top: false, Right: true, Bottom: false})
	table.SetAutoWrapText(false)
	table.SetCenterSeparator("|")
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	table.SetHeader([]string{wrapCell(headers[0], widths[0]), wrapCell(headers[1], widths[1])})

	for _, row := range rows {
		table.Append([]string{wrapCell(row[0], widths[0]), wrapCell(row[1], widths[1])})
	}

	table.Render()

	return nil
}

func (d *tableResourceDisplayer) SetResource(r cloud.Resource) {
	d.r = r
}
