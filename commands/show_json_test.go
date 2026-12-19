package commands

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	p "github.com/theazz/awless-ro/cloud/properties"
	"github.com/theazz/awless-ro/graph"
	"github.com/theazz/awless-ro/graph/resourcetest"
	"github.com/theazz/awless-ro/internal/golden"
)

// showGraph is a region holding a VPC with two subnets, three instances in one of
// them, and a security group applying on one instance.
func showGraph(t *testing.T) *graph.Graph {
	t.Helper()
	g := graph.NewGraph()
	if err := g.AddResource(
		resourcetest.Region("eu-west-1").Build(),
		resourcetest.VPC("vpc-1").Prop(p.Name, "main").Build(),
		resourcetest.Subnet("subnet-2").Prop(p.Vpc, "vpc-1").Build(),
		resourcetest.Subnet("subnet-1").Prop(p.Name, "private").Prop(p.Vpc, "vpc-1").Build(),
		resourcetest.Instance("i-1").Prop(p.Name, "web").Prop(p.State, "running").
			Prop(p.Launched, time.Date(2026, 10, 1, 8, 30, 0, 0, time.UTC)).Prop(p.Platform, "Windows").Build(),
		resourcetest.Instance("i-3").Prop(p.Name, "worker").Build(),
		resourcetest.Instance("i-2").Prop(p.Name, "db").Build(),
		resourcetest.SecurityGroup("sg-1").Prop(p.Name, "web").Build(),
	); err != nil {
		t.Fatal(err)
	}
	resourcetest.AddParents(g,
		"eu-west-1 -> vpc-1",
		"vpc-1 -> subnet-2", "vpc-1 -> subnet-1",
		"subnet-1 -> i-3", "subnet-1 -> i-1", "subnet-1 -> i-2",
		"vpc-1 -> sg-1",
	)
	sg, _ := g.GetResource("securitygroup", "sg-1")
	inst, _ := g.GetResource("instance", "i-1")
	if err := g.AddAppliesOnRelation(sg, inst); err != nil {
		t.Fatal(err)
	}
	return g
}

func TestShowJSONGolden(t *testing.T) {
	cases := []struct {
		name, typ, id string
		siblings      bool
	}{
		{"show-instance", "instance", "i-1", false},
		{"show-instance-siblings", "instance", "i-1", true},
		{"show-vpc", "vpc", "vpc-1", false},
		{"show-securitygroup", "securitygroup", "sg-1", false},
		{"show-region", "region", "eu-west-1", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var first []byte
			for i := range 5 {
				g := showGraph(t)
				res, err := g.GetResource(c.typ, c.id)
				if err != nil {
					t.Fatal(err)
				}
				out, err := buildShowOutput(res, g, c.siblings)
				if err != nil {
					t.Fatal(err)
				}
				var w bytes.Buffer
				if err := writeJSON(&w, out); err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					first = w.Bytes()
				} else if !bytes.Equal(w.Bytes(), first) {
					t.Fatalf("two runs differ:\n%s\n%s", first, w.Bytes())
				}
			}
			golden.Assert(t, c.name, first)
		})
	}
}

// newTypesShowGraph is a region holding one resource of each type that landed after
// --format json did. It is kept apart from showGraph so show-region.golden stays put.
func newTypesShowGraph(t *testing.T) *graph.Graph {
	t.Helper()
	created := time.Date(2026, 10, 1, 8, 30, 0, 0, time.UTC)
	tags := []string{"Env=prod"}
	g := graph.NewGraph()
	if err := g.AddResource(
		resourcetest.Region("eu-west-1").Build(),
		resourcetest.FileSystem("fs-1").Prop(p.Name, "shared").Prop(p.State, "available").
			Prop(p.MountTargetCount, 0).Prop(p.Size, 6144).Prop(p.Encrypted, true).Prop(p.Created, created).Prop(p.Tags, tags).Build(),
		resourcetest.Table("users").Prop(p.Name, "users").Prop(p.State, "ACTIVE").Prop(p.ItemCount, 1200).
			Prop(p.Size, 524288).Prop(p.BillingMode, "PAY_PER_REQUEST").Prop(p.Created, created).Build(),
		resourcetest.EksCluster("prod").Prop(p.Name, "prod").Prop(p.State, "ACTIVE").Prop(p.Version, "1.31").
			Prop(p.Endpoint, "https://ABCDEF.gr7.eu-west-1.eks.amazonaws.com").Prop(p.Created, created).Prop(p.Tags, tags).Build(),
		resourcetest.KmsKey("key-1").Prop(p.Description, "app data").Prop(p.State, "Enabled").
			Prop(p.KeyManager, "CUSTOMER").Prop(p.KeySpec, "SYMMETRIC_DEFAULT").Prop(p.MultiRegion, false).Prop(p.Created, created).Build(),
		resourcetest.Secret("secret-1").Prop(p.Name, "db").Prop(p.RotationEnabled, true).
			Prop(p.LastRotated, created).Prop(p.Created, created).Prop(p.Tags, tags).Build(),
		resourcetest.Parameter("param-1").Prop(p.Name, "/app/db/host").Prop(p.Type, "SecureString").
			Prop(p.Tier, "Standard").Prop(p.Version, "3").Prop(p.Modified, created).Build(),
		resourcetest.Api("a1b2c3").Prop(p.Name, "public").Prop(p.Protocol, "HTTP").
			Prop(p.Endpoint, "https://a1b2c3.execute-api.eu-west-1.amazonaws.com").Prop(p.Created, created).Prop(p.Tags, tags).Build(),
		resourcetest.Trail("trail-1").Prop(p.Name, "audit").Prop(p.Bucket, "audit-logs").
			Prop(p.MultiRegion, true).Prop(p.LogFileValidation, true).Build(),
		resourcetest.LogGroup("loggroup-1").Prop(p.Name, "/app/web").Prop(p.RetentionDays, 30).
			Prop(p.Size, 2048).Prop(p.Created, created).Build(),
	); err != nil {
		t.Fatal(err)
	}
	resourcetest.AddParents(g,
		"eu-west-1 -> fs-1", "eu-west-1 -> users", "eu-west-1 -> prod",
		"eu-west-1 -> key-1", "eu-west-1 -> secret-1", "eu-west-1 -> param-1",
		"eu-west-1 -> a1b2c3", "eu-west-1 -> trail-1", "eu-west-1 -> loggroup-1",
	)
	return g
}

func TestShowJSONGoldenNewTypes(t *testing.T) {
	cases := []struct{ name, typ, id string }{
		{"show-filesystem", "filesystem", "fs-1"},
		{"show-table", "table", "users"},
		{"show-ekscluster", "ekscluster", "prod"},
		{"show-kmskey", "kmskey", "key-1"},
		{"show-secret", "secret", "secret-1"},
		{"show-parameter", "parameter", "param-1"},
		{"show-api", "api", "a1b2c3"},
		{"show-trail", "trail", "trail-1"},
		{"show-loggroup", "loggroup", "loggroup-1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var first []byte
			for i := range 5 {
				g := newTypesShowGraph(t)
				res, err := g.GetResource(c.typ, c.id)
				if err != nil {
					t.Fatal(err)
				}
				out, err := buildShowOutput(res, g, false)
				if err != nil {
					t.Fatal(err)
				}
				var w bytes.Buffer
				if err := writeJSON(&w, out); err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					first = w.Bytes()
				} else if !bytes.Equal(w.Bytes(), first) {
					t.Fatalf("two runs differ:\n%s\n%s", first, w.Bytes())
				}
			}
			golden.Assert(t, c.name, first)
		})
	}
}

// A resource reads the same from show as from list: show's "properties" is exactly
// what list --format json prints for it.
func TestShowPropertiesAreTheListObject(t *testing.T) {
	g := showGraph(t)
	res, _ := g.GetResource("instance", "i-1")
	out, err := buildShowOutput(res, g, false)
	if err != nil {
		t.Fatal(err)
	}
	var fromShow, fromList bytes.Buffer
	if err := writeJSON(&fromShow, out.Properties); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(&fromList, res.Properties()); err != nil {
		t.Fatal(err)
	}
	if fromShow.String() != fromList.String() {
		t.Fatalf("show:\n%s\nlist:\n%s", fromShow.String(), fromList.String())
	}
}

// show --format json withholds a bootstrap script as the table does, and
// --values-for UserData, which names it, still prints it.
func TestShowJSONWithholdsUserData(t *testing.T) {
	const script = "IyEvYmluL2Jhc2gKZXhwb3J0IERCX1BBU1NXT1JEPWh1bnRlcjI="
	g := graph.NewGraph()
	if err := g.AddResource(
		resourcetest.LaunchConfig("lc-1").Prop(p.Name, "web-lc").Prop(p.UserData, script).Build(),
	); err != nil {
		t.Fatal(err)
	}
	res, err := g.GetResource("launchconfiguration", "lc-1")
	if err != nil {
		t.Fatal(err)
	}

	out, err := buildShowOutput(res, g, false)
	if err != nil {
		t.Fatal(err)
	}
	notice, _ := out.Properties[p.UserData].(string)
	if strings.Contains(notice, script) || !strings.Contains(notice, "withheld") {
		t.Errorf("show --format json UserData = %v, want the withheld notice", out.Properties[p.UserData])
	}

	savedFormat, savedStdout := formatGlobalFlag, stdout
	t.Cleanup(func() { formatGlobalFlag, stdout = savedFormat, savedStdout })
	var w bytes.Buffer
	formatGlobalFlag, stdout = "json", &w
	showResourceValuesOnlyFor(res, []string{"UserData"})
	if !json.Valid(w.Bytes()) {
		t.Fatalf("--values-for UserData --format json is not JSON: %s", w.String())
	}
	if !strings.Contains(w.String(), script) {
		t.Errorf("--values-for UserData should print the value it names: %s", w.String())
	}
}
