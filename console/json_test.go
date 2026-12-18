package console

import (
	"bytes"
	"encoding/json"
	"math"
	"net"
	"testing"
	"time"

	"github.com/theazz/awless-ro/cloud"
	p "github.com/theazz/awless-ro/cloud/properties"
	"github.com/theazz/awless-ro/graph"
	"github.com/theazz/awless-ro/graph/resourcetest"
	"github.com/theazz/awless-ro/internal/golden"
)

// jsonGraph holds the value types a listing carries: strings, integers, booleans,
// dates, string lists, and firewall rules whose order the graph does not keep.
func jsonGraph(t *testing.T) *graph.Graph {
	t.Helper()
	cidr := func(s string) *net.IPNet {
		_, n, err := net.ParseCIDR(s)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	launched := time.Date(2026, 10, 1, 8, 30, 0, 0, time.UTC)
	g := graph.NewGraph()
	err := g.AddResource(
		resourcetest.Instance("i-2").Prop(p.Name, "web").Prop(p.State, "running").Prop(p.Launched, launched).Prop(p.Platform, "Linux/UNIX").
			Prop(p.SecurityGroups, []string{"sg-2", "sg-1"}).Build(),
		resourcetest.Instance("i-1").Prop(p.Name, "db").Prop(p.State, "stopped").Build(),
		resourcetest.Subnet("subnet-1").Prop(p.Public, true).Prop(p.Vpc, "vpc-1").Build(),
		resourcetest.SecurityGroup("sg-1").Prop(p.Name, "web").
			Prop(p.InboundRules, []*graph.FirewallRule{
				{PortRange: graph.PortRange{FromPort: 443, ToPort: 443}, Protocol: "tcp", IPRanges: []*net.IPNet{cidr("10.0.0.0/8"), cidr("0.0.0.0/0")}},
				{PortRange: graph.PortRange{FromPort: 22, ToPort: 22}, Protocol: "tcp", Sources: []string{"sg-2"}},
			}).Build(),
	)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// newTypesGraph holds the resource types that landed after --format json did, each
// with the properties its aws/conv mapping produces. Two tables come in out of id
// order, and one of the two log groups has no retention.
func newTypesGraph(t *testing.T) *graph.Graph {
	t.Helper()
	created := time.Date(2026, 10, 1, 8, 30, 0, 0, time.UTC)
	tags := []string{"Env=prod"}
	g := graph.NewGraph()
	err := g.AddResource(
		resourcetest.FileSystem("fs-1").Prop(p.Arn, "arn:aws:elasticfilesystem:eu-west-1:123456789012:file-system/fs-1").
			Prop(p.Name, "shared").Prop(p.State, "available").Prop(p.MountTargetCount, 0).
			Prop(p.AvailabilityZone, "eu-west-1a").Prop(p.Size, 6144).Prop(p.PerformanceMode, "generalPurpose").
			Prop(p.ThroughputMode, "bursting").Prop(p.Encrypted, true).Prop(p.Created, created).Prop(p.Tags, tags).Build(),
		resourcetest.Table("users").Prop(p.Arn, "arn:aws:dynamodb:eu-west-1:123456789012:table/users").
			Prop(p.Name, "users").Prop(p.State, "ACTIVE").Prop(p.ItemCount, 1200).Prop(p.Size, 524288).
			Prop(p.BillingMode, "PAY_PER_REQUEST").Prop(p.Created, created).Build(),
		resourcetest.Table("orders").Prop(p.Arn, "arn:aws:dynamodb:eu-west-1:123456789012:table/orders").
			Prop(p.Name, "orders").Prop(p.State, "ACTIVE").Prop(p.ItemCount, 0).Prop(p.Size, 0).
			Prop(p.BillingMode, "PROVISIONED").Prop(p.Created, created).Build(),
		resourcetest.EksCluster("prod").Prop(p.Arn, "arn:aws:eks:eu-west-1:123456789012:cluster/prod").
			Prop(p.Name, "prod").Prop(p.State, "ACTIVE").Prop(p.Version, "1.31").Prop(p.PlatformVersion, "eks.12").
			Prop(p.Endpoint, "https://ABCDEF.gr7.eu-west-1.eks.amazonaws.com").Prop(p.Created, created).Prop(p.Tags, tags).Build(),
		resourcetest.KmsKey("1234abcd-12ab-34cd-56ef-1234567890ab").
			Prop(p.Arn, "arn:aws:kms:eu-west-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab").
			Prop(p.Description, "app data").Prop(p.State, "Enabled").Prop(p.KeyManager, "CUSTOMER").
			Prop(p.KeyUsage, "ENCRYPT_DECRYPT").Prop(p.KeySpec, "SYMMETRIC_DEFAULT").Prop(p.MultiRegion, false).
			Prop(p.Created, created).Build(),
		resourcetest.Secret("arn:aws:secretsmanager:eu-west-1:123456789012:secret:db-AbCdEf").
			Prop(p.Arn, "arn:aws:secretsmanager:eu-west-1:123456789012:secret:db-AbCdEf").
			Prop(p.Name, "db").Prop(p.Description, "database credentials").Prop(p.RotationEnabled, true).
			Prop(p.LastRotated, created).Prop(p.Modified, created).Prop(p.LastAccessed, created).
			Prop(p.Created, created).Prop(p.Tags, tags).Build(),
		resourcetest.Parameter("/app/db/host").Prop(p.Arn, "arn:aws:ssm:eu-west-1:123456789012:parameter/app/db/host").
			Prop(p.Name, "/app/db/host").Prop(p.Type, "SecureString").Prop(p.Tier, "Standard").Prop(p.Version, "3").
			Prop(p.Description, "database host").Prop(p.KMSKey, "alias/aws/ssm").Prop(p.Modified, created).
			Prop(p.ModifiedBy, "arn:aws:iam::123456789012:user/ops").Build(),
		resourcetest.Api("a1b2c3").Prop(p.Name, "public").Prop(p.Protocol, "HTTP").
			Prop(p.Endpoint, "https://a1b2c3.execute-api.eu-west-1.amazonaws.com").Prop(p.Description, "public api").
			Prop(p.Created, created).Prop(p.Tags, tags).Build(),
		resourcetest.Trail("arn:aws:cloudtrail:eu-west-1:123456789012:trail/audit").
			Prop(p.Arn, "arn:aws:cloudtrail:eu-west-1:123456789012:trail/audit").Prop(p.Name, "audit").
			Prop(p.Bucket, "audit-logs").Prop(p.MultiRegion, true).Prop(p.OrganizationTrail, false).
			Prop(p.LogFileValidation, true).Build(),
		resourcetest.LogGroup("arn:aws:logs:eu-west-1:123456789012:log-group:/app/web").
			Prop(p.Arn, "arn:aws:logs:eu-west-1:123456789012:log-group:/app/web").Prop(p.Name, "/app/web").
			Prop(p.Class, "STANDARD").Prop(p.RetentionDays, 30).Prop(p.Size, 2048).Prop(p.Created, created).Build(),
		resourcetest.LogGroup("arn:aws:logs:eu-west-1:123456789012:log-group:/app/batch").
			Prop(p.Arn, "arn:aws:logs:eu-west-1:123456789012:log-group:/app/batch").Prop(p.Name, "/app/batch").
			Prop(p.Class, "STANDARD").Prop(p.Size, 0).Prop(p.Created, created).Build(),
	)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func printJSON(t *testing.T, g *graph.Graph, opts ...optsFn) []byte {
	t.Helper()
	displayer, err := BuildOptions(append([]optsFn{WithFormat("json")}, opts...)...).SetSource(g).Build()
	if err != nil {
		t.Fatal(err)
	}
	var w bytes.Buffer
	if err := displayer.Print(&w); err != nil {
		t.Fatal(err)
	}
	return w.Bytes()
}

func TestListJSONGolden(t *testing.T) {
	cases := []struct {
		name string
		g    func(*testing.T) *graph.Graph
		opts []optsFn
	}{
		{"list-instances", jsonGraph, []optsFn{WithRdfType("instance")}},
		{"list-securitygroups", jsonGraph, []optsFn{WithRdfType("securitygroup")}},
		{"list-instances-ids", jsonGraph, []optsFn{WithRdfType("instance"), WithIDsOnly(true)}},
		{"list-instances-empty", func(*testing.T) *graph.Graph { return graph.NewGraph() }, []optsFn{WithRdfType("instance")}},
		{"list-service", jsonGraph, nil},
		{"list-service-empty", func(*testing.T) *graph.Graph { return graph.NewGraph() }, nil},
		{"list-service-ids", jsonGraph, []optsFn{WithIDsOnly(true)}},
		{"list-filesystems", newTypesGraph, []optsFn{WithRdfType(cloud.FileSystem)}},
		{"list-tables", newTypesGraph, []optsFn{WithRdfType(cloud.Table)}},
		{"list-eksclusters", newTypesGraph, []optsFn{WithRdfType(cloud.EksCluster)}},
		{"list-kmskeys", newTypesGraph, []optsFn{WithRdfType(cloud.KmsKey)}},
		{"list-secrets", newTypesGraph, []optsFn{WithRdfType(cloud.Secret)}},
		{"list-parameters", newTypesGraph, []optsFn{WithRdfType(cloud.Parameter)}},
		{"list-apis", newTypesGraph, []optsFn{WithRdfType(cloud.Api)}},
		{"list-trails", newTypesGraph, []optsFn{WithRdfType(cloud.Trail)}},
		{"list-loggroups", newTypesGraph, []optsFn{WithRdfType(cloud.LogGroup)}},
		{"list-service-newtypes", newTypesGraph, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Several times over freshly built graphs: what the graph does not keep in
			// order must still come out the same every time.
			first := printJSON(t, c.g(t), c.opts...)
			for range 5 {
				if again := printJSON(t, c.g(t), c.opts...); !bytes.Equal(again, first) {
					t.Fatalf("two runs differ:\n%s\n%s", first, again)
				}
			}
			golden.Assert(t, c.name, first)
		})
	}
}

// The table shows "never" for a log group without retention (#83); JSON leaves the
// key out, as it did before, so scripts keep testing for its absence.
func TestJSONLogGroupWithoutRetentionHasNoRetentionDays(t *testing.T) {
	res, err := newTypesGraph(t).GetResource(cloud.LogGroup, "arn:aws:logs:eu-west-1:123456789012:log-group:/app/batch")
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := JSONProperties(res)[p.RetentionDays]; ok {
		t.Fatalf("RetentionDays = %v, want no key", v)
	}
}

// --ids keeps its porcelain lines in every format but JSON.
func TestIDsOnlyStaysPorcelainOutsideJSON(t *testing.T) {
	displayer, err := BuildOptions(WithRdfType("instance"), WithFormat("csv"), WithIDsOnly(true)).SetSource(jsonGraph(t)).Build()
	if err != nil {
		t.Fatal(err)
	}
	var w bytes.Buffer
	if err := displayer.Print(&w); err != nil {
		t.Fatal(err)
	}
	if got, want := w.String(), "i-1\ni-2"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// encoding/json refuses NaN and the infinities, and one such value used to fail the
// whole listing.
func TestJSONPropertiesWritesNonNumbersAsNull(t *testing.T) {
	res := resourcetest.Instance("i-1").Prop(p.Name, "x").Build()
	res.Properties()["Ratio"] = math.NaN()
	res.Properties()["Ceiling"] = math.Inf(1)
	res.Properties()["Load"] = 0.5

	out, err := json.Marshal(JSONProperties(res))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(out), `{"Ceiling":null,"ID":"i-1","Load":0.5,"Name":"x","Ratio":null}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

// UserData is withheld in JSON as in the table: bootstrap scripts hold passwords and
// tokens. Only a request naming the property gets the value.
func TestJSONWithholdsUserData(t *testing.T) {
	script := "IyEvYmluL2Jhc2gKZXhwb3J0IERCX1BBU1NXT1JEPWh1bnRlcjI="
	lc := resourcetest.LaunchConfig("lc-1").Prop(p.Name, "web-lc").Prop(p.UserData, script).Build()

	got := JSONProperties(lc)
	if got[p.UserData] == script {
		t.Fatalf("JSONProperties returned the UserData value")
	}
	if want := withheldNotice(p.UserData, script); got[p.UserData] != want {
		t.Errorf("UserData = %q, want the notice %q", got[p.UserData], want)
	}
	if got[p.Name] != "web-lc" {
		t.Errorf("other properties must be untouched, Name = %v", got[p.Name])
	}

	if all := JSONPropertiesWithheldToo(lc); all[p.UserData] != script {
		t.Errorf("JSONPropertiesWithheldToo UserData = %v, want the value", all[p.UserData])
	}

	g := graph.NewGraph()
	if err := g.AddResource(lc); err != nil {
		t.Fatal(err)
	}
	var w bytes.Buffer
	d, err := BuildOptions(WithRdfType("launchconfiguration"), WithFormat("json")).SetSource(g).Build()
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Print(&w); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(w.Bytes(), []byte(script)) {
		t.Errorf("list --format json printed the UserData value: %s", w.String())
	}

	// `list <service> --format json` has a displayer of its own.
	service := printJSON(t, g)
	if bytes.Contains(service, []byte(script)) {
		t.Errorf("list <service> --format json printed the UserData value: %s", service)
	}
	if !bytes.Contains(service, []byte("withheld")) {
		t.Errorf("list <service> --format json should carry the notice: %s", service)
	}
}
