package awsconv

import (
	"encoding/json"
	"regexp"
	"slices"
	"testing"

	"github.com/theazz/awless-ro/cloud"
	"github.com/theazz/awless-ro/cloud/properties"
	"github.com/theazz/awless-ro/console"
)

// list and show must never print a secret value, a parameter value or key
// material, in any format. The JSON of these types is therefore pinned to an
// allowlist: a new mapping in model.go fails here until someone has checked it
// carries metadata only and added it below.
//
// The lists are exactly the model.go mappings plus ID, which NewResource itself
// adds to every resource.
var metadataOnlyAllowlist = map[string][]string{
	cloud.Secret: {
		properties.ID, properties.Arn, properties.Name, properties.Description,
		properties.RotationEnabled, properties.LastRotated, properties.Modified,
		properties.LastAccessed, properties.Created, properties.Tags,
	},
	cloud.Parameter: {
		properties.ID, properties.Arn, properties.Name, properties.Type, properties.Tier,
		properties.Version, properties.Description, properties.KMSKey,
		properties.Modified, properties.ModifiedBy,
	},
	cloud.KmsKey: {
		properties.ID, properties.Arn, properties.Description, properties.State,
		properties.KeyManager, properties.KeyUsage, properties.KeySpec,
		properties.MultiRegion, properties.Created,
	},
}

var valueLike = regexp.MustCompile(`(?i)value|secretstring|secretbinary|plaintext|ciphertext|password|keymaterial`)

func TestMetadataOnlyTypesCarryNoValueInJSON(t *testing.T) {
	for _, rtype := range []string{cloud.Secret, cloud.Parameter, cloud.KmsKey} {
		for prop, trans := range awsResourcesDef[rtype] {
			if valueLike.MatchString(prop) || valueLike.MatchString(trans.name) {
				t.Errorf("%s: property %s reads source field %q, which looks like a value", rtype, prop, trans.name)
			}
		}

		protos := sdkPrototypes[rtype]
		if len(protos) == 0 {
			t.Fatalf("%s: no SDK prototype", rtype)
		}
		for _, proto := range protos {
			source, _ := fillPrototype(t, rtype, proto())
			res, err := NewResource(source)
			if err != nil {
				t.Fatalf("%s: %s", rtype, err)
			}
			b, err := json.Marshal(console.JSONProperties(res))
			if err != nil {
				t.Fatal(err)
			}
			var obj map[string]interface{}
			if err := json.Unmarshal(b, &obj); err != nil {
				t.Fatal(err)
			}
			var got []string
			for k := range obj {
				got = append(got, k)
				if valueLike.MatchString(k) {
					t.Errorf("%s: JSON key %q looks like a value", rtype, k)
				}
			}
			want := append([]string(nil), metadataOnlyAllowlist[rtype]...)
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("%s: JSON keys\n got  %v\n want %v", rtype, got, want)
			}
		}
	}
}
