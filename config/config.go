package config

import (
	"bytes"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/theazz/awless-ro/aws/config"
	"github.com/theazz/awless-ro/database"
)

var (
	Config   = map[string]interface{}{}
	Defaults = map[string]interface{}{}
)

const (
	configDatabaseKey   = "userconfig"
	defaultsDatabaseKey = "defaults"

	//Config
	autosyncConfigKey = "autosync"
	RegionConfigKey   = "aws.region"
	ProfileConfigKey  = "aws.profile"

	//Config prefix
	awsCloudPrefix = "aws."
)

var configDefinitions = map[string]*Definition{
	autosyncConfigKey:  {help: "Automatically synchronize your cloud locally", defaultValue: "true", parseParamFn: parseBool},
	RegionConfigKey:    {help: "AWS region", parseParamFn: awsconfig.ParseRegion, stdinParamProviderFn: awsconfig.StdinRegionSelector, onUpdateFns: []onUpdateFunc{runSyncWithUpdatedRegion}},
	ProfileConfigKey:   {help: "AWS profile", defaultValue: "default"},
	"aws.infra.sync":   {help: "Enable/disable sync of infra services (EC2, RDS, etc.) (when empty: true)", defaultValue: "true", parseParamFn: parseBool},
	"aws.access.sync":  {help: "Enable/disable sync of IAM service (when empty: true)", defaultValue: "true", parseParamFn: parseBool},
	"aws.storage.sync": {help: "Enable/disable sync of S3 service (when empty: true)", defaultValue: "true", parseParamFn: parseBool},
	// The three keys below are off by default, and their help said "(when empty:
	// true)" while sitting next to the value false in `config list`. That phrase
	// describes the fetchers' fallback when a key is absent, which a user never sees
	// because the key is always written. What they need to know is that it is off
	// and why, since the cost is what makes it off: a call per bucket, a call per
	// hosted zone, a call per metric.
	"aws.storage.s3object.sync": {help: "Sync S3 objects: off by default, one API call per bucket", defaultValue: "false", parseParamFn: parseBool},
	"aws.dns.sync":              {help: "Enable/disable sync of DNS service (when empty: true)", defaultValue: "true", parseParamFn: parseBool},
	"aws.dns.record.sync":       {help: "Sync DNS records: off by default, one API call per hosted zone", defaultValue: "false", parseParamFn: parseBool},
	"aws.notification.sync":     {help: "Enable/disable sync of SNS service (when empty: true)", defaultValue: "true", parseParamFn: parseBool},
	"aws.monitoring.sync":       {help: "Sync CloudWatch metrics, alarms and log groups: off by default, large in busy accounts", defaultValue: "false", parseParamFn: parseBool},
	"aws.lambda.sync":           {help: "Enable/disable sync of Lambda service (when empty: true)", defaultValue: "true", parseParamFn: parseBool},
	"aws.messaging.sync":        {help: "Enable/disable sync of SQS/SNS service (when empty: true)", defaultValue: "true", parseParamFn: parseBool},
	"aws.cdn.sync":              {help: "Enable/disable sync of CloudFront service (when empty: true)", defaultValue: "true", parseParamFn: parseBool},
	"aws.cloudformation.sync":   {help: "Enable/disable sync of CloudFormation service (when empty: true)", defaultValue: "true", parseParamFn: parseBool},
	"aws.cloudtrail.sync":       {help: "Enable/disable sync of CloudTrail service (when empty: true)", defaultValue: "true", parseParamFn: parseBool},
	"aws.efs.sync":              {help: "Enable/disable sync of EFS service (when empty: true)", defaultValue: "true", parseParamFn: parseBool},
	"aws.secretsmanager.sync":   {help: "Sync Secrets Manager secrets (metadata only): off by default", defaultValue: "false", parseParamFn: parseBool},
	"aws.ssm.sync":              {help: "Sync SSM parameter metadata: off by default, large in busy accounts", defaultValue: "false", parseParamFn: parseBool},
	"aws.dynamodb.sync":         {help: "Enable/disable sync of DynamoDB service (when empty: true)", defaultValue: "true", parseParamFn: parseBool},
	"aws.eks.sync":              {help: "Enable/disable sync of EKS service (when empty: true)", defaultValue: "true", parseParamFn: parseBool},
	"aws.apigatewayv2.sync":     {help: "Enable/disable sync of API Gateway v2 service (when empty: true)", defaultValue: "true", parseParamFn: parseBool},
	"aws.kms.sync":              {help: "Sync KMS keys: off by default, one API call per key", defaultValue: "false", parseParamFn: parseBool},
}

// defaultsDefinitions is empty: every entry it used to hold (instance.type,
// instance.count, securitygroup.protocol, volume.device and so on) supplied
// default parameters to the create/delete commands, and nothing reads them now
// that those commands are gone. A setting the user can change with no effect is
// worse than no setting at all.
//
// The map and the Defaults store behind it are kept rather than deleted: they
// still back the legacy "region" and "sync.auto" keys that older local
// databases may contain, and a read-only default may well show up later.
var defaultsDefinitions = map[string]*Definition{}

var deprecated = map[string]string{
	"sync.auto": autosyncConfigKey,
	"region":    RegionConfigKey,
}

var TriggerSyncOnConfigUpdate bool

type onUpdateFunc func(interface{})

type Definition struct {
	help                 string
	parseParamFn         func(string) (interface{}, error)
	stdinParamProviderFn func() string
	onUpdateFns          []onUpdateFunc
	defaultValue         string
}

func LoadConfig() error {
	err := database.Execute(func(db *database.DB) (dberr error) {
		Config, dberr = db.GetConfigs(configDatabaseKey)
		if dberr != nil {
			return fmt.Errorf("config: load config: %s", dberr)
		}

		Defaults, dberr = db.GetConfigs(defaultsDatabaseKey)
		if dberr != nil {
			return fmt.Errorf("config: load defaults: %s", dberr)
		}
		return
	})
	if err != nil {
		return err
	}

	fillMissingSyncDefaults()
	return nil
}

// fillMissingSyncDefaults gives every sync key the stored config lacks its
// declared default, in memory only. Defaults are written to the database on first
// install, so a sync key added in a later release is missing from every older
// install, and a missing sync key reads as on: a service that is off by default
// would sync there anyway.
func fillMissingSyncDefaults() {
	for key, def := range configDefinitions {
		if _, ok := Config[key]; ok || !strings.HasSuffix(key, ".sync") || def.parseParamFn == nil {
			continue
		}
		if v, err := def.parseParamFn(def.defaultValue); err == nil {
			Config[key] = v
		}
	}
}

func DisplayConfig() string {
	if defaults := displayDefaults(); defaults != "" {
		return fmt.Sprintf("%s\n%s", displayConfig(), defaults)
	}
	return displayConfig()
}

// Values is what DisplayConfig shows, as data: every stored key with its value,
// from the config and the defaults stores alike, and every known config key that is
// not set, as nil. `config get` reads both stores the same way.
func Values() map[string]interface{} {
	values := make(map[string]interface{}, len(Config)+len(Defaults)+len(configDefinitions))
	for k := range configDefinitions {
		values[k] = nil
	}
	for k, v := range Defaults {
		values[k] = v
	}
	// Config last: Get prefers it over Defaults when a key is in both.
	for k, v := range Config {
		values[k] = v
	}
	return values
}

func InitConfig(fromEnv map[string]string) error {
	for k, v := range configDefinitions {
		val := v.defaultValue
		if vv, ok := fromEnv[k]; ok {
			val = vv
		}
		if err := Set(k, val); err != nil {
			return err
		}
	}
	for k, v := range defaultsDefinitions {
		val := v.defaultValue
		if vv, ok := fromEnv[k]; ok {
			val = vv
		}
		if err := Set(k, val); err != nil {
			return err
		}
	}
	return nil
}

func Set(key, value string) error {
	v, def, isConf, err := setVolatile(key, value)
	if err != nil {
		return err
	}
	var databaseKey string
	if isConf {
		databaseKey = configDatabaseKey
	} else {
		databaseKey = defaultsDatabaseKey
	}

	if err := database.Execute(func(db *database.DB) error {
		return db.SetConfig(databaseKey, key, v)
	}); err != nil {
		return err
	}

	if def != nil {
		for _, fn := range def.onUpdateFns {
			fn(v)
		}
	}

	return nil
}

func SetProfileCallback(value string) error {
	return Set(ProfileConfigKey, value)
}

func Unset(key string) error {
	var dbKey string
	if _, ok := Config[key]; ok {
		delete(Config, key)
		dbKey = configDatabaseKey
	}
	if _, ok := Defaults[key]; ok {
		delete(Defaults, key)
		dbKey = defaultsDatabaseKey
	}
	if dbKey != "" {
		if err := database.Execute(func(db *database.DB) error {
			return db.UnsetConfig(dbKey, key)
		}); err != nil {
			return fmt.Errorf("unset config: %s", err)
		}
	}

	return nil
}

func Get(key string) (interface{}, bool) {
	if v, ok := Config[key]; ok {
		return v, ok
	}
	v, ok := Defaults[key]
	return v, ok
}

func SetVolatile(key, value string) error {
	_, _, _, err := setVolatile(key, value)
	return err
}

func InteractiveSet(key string) error {
	var val string
	if def, ok := configDefinitions[key]; ok && def.stdinParamProviderFn != nil {
		val = def.stdinParamProviderFn()
	} else if def, ok := defaultsDefinitions[key]; ok && def.stdinParamProviderFn != nil {
		val = def.stdinParamProviderFn()
	} else {
		val = defaultStdinParamProvider()
	}
	return Set(key, val)
}

func parseBool(i string) (interface{}, error) {
	b, err := strconv.ParseBool(i)
	if err != nil {
		return b, fmt.Errorf("invalid value, expected a boolean, got '%s'", i)
	}
	return b, nil
}

func parseInt(a string) (interface{}, error) {
	i, err := strconv.Atoi(a)
	if err != nil {
		return i, fmt.Errorf("invalid value, expected an int, got '%s'", a)
	}
	return i, nil
}

func defaultParser(value string) (interface{}, error) {
	if num, err := strconv.Atoi(value); err == nil {
		return num, nil
	}
	if b, err := strconv.ParseBool(value); err == nil {
		return b, nil
	}
	return value, nil
}

func defaultStdinParamProvider() string {
	var value string
	for value == "" {
		fmt.Fprint(os.Stderr, "Value ? > ")
		fmt.Scan(&value)
	}
	return value
}

func setVolatile(key, value string) (interface{}, *Definition, bool, error) {
	var isConf bool
	confDef, confOk := configDefinitions[key]
	defDef, defOk := defaultsDefinitions[key]
	var def *Definition
	switch {
	case confOk && defOk:
		return nil, def, isConf, fmt.Errorf("%s can not be in both config and defaults", key)
	case confOk:
		isConf = true
		def = confDef
	case defOk:
		def = defDef
	default:
		if strings.Contains(key, awsCloudPrefix) {
			isConf = true
		}
	}
	var v interface{}
	var err error
	if def != nil && def.parseParamFn != nil {
		if v, err = def.parseParamFn(value); err != nil {
			return nil, def, isConf, err
		}
	} else {
		if v, err = defaultParser(value); err != nil {
			return nil, def, isConf, err
		}
	}
	if isConf {
		Config[key] = v
	} else {
		Defaults[key] = v
	}
	return v, def, isConf, nil
}

func displayConfig() string {
	var b bytes.Buffer
	b.WriteString("# Config parameters\n")
	t := tabwriter.NewWriter(&b, 0, 0, 3, ' ', 0)
	var keys []string
	for k := range Config {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(t, "\t%s:\t%v\t(%[2]T)", k, Config[k])
		if def, ok := configDefinitions[k]; ok && def.help != "" {
			fmt.Fprintf(t, "\t# %s\n", def.help)
		} else {
			fmt.Fprintln(t)
		}
	}
	for k := range configDefinitions {
		if _, ok := Config[k]; !ok {
			fmt.Fprintf(t, "\t%s:\t\t", k)
			if def, ok := configDefinitions[k]; ok && def.help != "" {
				fmt.Fprintf(t, "\t# %s\n", def.help)
			} else {
				fmt.Fprintln(t)
			}
		}
	}
	t.Flush()
	return b.String()
}

// displayDefaults renders the Defaults store. Since defaultsDefinitions is
// empty, in practice this only ever shows keys the user set themselves or keys
// inherited from an older local database, so each section is emitted only when
// it has something in it.
func displayDefaults() string {
	var keys []string
	for k := range Defaults {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var predefined, userDefined bytes.Buffer
	pt := tabwriter.NewWriter(&predefined, 0, 0, 3, ' ', 0)
	ut := tabwriter.NewWriter(&userDefined, 0, 0, 3, ' ', 0)

	var predefinedCount, userDefinedCount int

	for _, k := range keys {
		def, known := defaultsDefinitions[k]
		if !known {
			userDefinedCount++
			fmt.Fprintf(ut, "\t%s:\t%v\t(%[2]T)", k, Defaults[k])
			if newKey, ok := deprecated[k]; ok {
				fmt.Fprintf(ut, "\t# DEPRECATED, update with `awless-ro config set %s` `awless-ro config unset %s`", newKey, k)
			}
			fmt.Fprintln(ut)
			continue
		}
		predefinedCount++
		if def.help != "" {
			fmt.Fprintf(pt, "\t%s:\t%v\t(%[2]T)\t# %s\n", k, Defaults[k], def.help)
		} else {
			fmt.Fprintf(pt, "\t%s:\t%v\t(%[2]T)\n", k, Defaults[k])
		}
	}

	for k, def := range defaultsDefinitions {
		if _, set := Defaults[k]; set {
			continue
		}
		predefinedCount++
		fmt.Fprintf(pt, "\t%s:\t \t(UNSET)", k)
		if def.help != "" {
			fmt.Fprintf(pt, "\t# %s\n", def.help)
		} else {
			fmt.Fprintln(pt)
		}
	}

	pt.Flush()
	ut.Flush()

	if predefinedCount == 0 && userDefinedCount == 0 {
		return ""
	}

	var b bytes.Buffer
	b.WriteString("# Defaults\n")
	if predefinedCount > 0 {
		b.WriteString("   ## Predefined\n")
		b.Write(predefined.Bytes())
	}
	if userDefinedCount > 0 {
		if predefinedCount > 0 {
			b.WriteString("\n")
		}
		b.WriteString("   ## User defined\n")
		b.Write(userDefined.Bytes())
	}
	return b.String()
}

func runSyncWithUpdatedRegion(i interface{}) {
	// The first run writes the region for the first time; it does not change it.
	// Treating the two the same meant the first command anyone ever ran pulled the
	// whole account before doing its own work — `whoami`, which needs a single
	// GetCallerIdentity, waited on nine services and several thousand resources.
	//
	// Nothing needed that. Commands fetch what they need when they are not given
	// --local, and a local copy is what `sync` is for. Reacting to an explicit
	// region change is still worth it: the local graph is per-region, so the one
	// already on disk is about somewhere else.
	if AwlessFirstInstall {
		return
	}

	if !GetAutosync() {
		return
	}

	if !awsconfig.IsValidRegion(fmt.Sprint(i)) {
		return
	}

	TriggerSyncOnConfigUpdate = true
}
