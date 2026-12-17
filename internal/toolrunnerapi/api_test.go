package toolrunnerapi

import "testing"

func TestCatalogExposesRuntimePythonPackageInstaller(t *testing.T) {
	pip, ok := Catalog["pip3"]
	if !ok || pip.Binary != "pip3" {
		t.Fatalf("pip3 catalog entry = %#v, present=%v", pip, ok)
	}
	python, ok := Catalog["python3"]
	if !ok || python.Binary != "python3" {
		t.Fatalf("python3 catalog entry = %#v, present=%v", python, ok)
	}
}

func TestCatalogExposesYsoSerial(t *testing.T) {
	tool, ok := Catalog["ysoserial"]
	if !ok || tool.Binary != "ysoserial" {
		t.Fatalf("ysoserial catalog entry = %#v, present=%v", tool, ok)
	}
}

func TestCatalogExposesReconAndAPIToolchain(t *testing.T) {
	want := map[string]string{
		"bbot":       "/opt/security-tools/bbot/bin/bbot",
		"httpx":      "httpx-toolkit",
		"katana":     "katana",
		"dalfox":     "dalfox",
		"kiterunner": "kr",
		"jwt-tool":   "jwt_tool",
	}
	for name, binary := range want {
		tool, ok := Catalog[name]
		if !ok || tool.Binary != binary {
			t.Errorf("%s catalog entry = %#v, present=%v", name, tool, ok)
		}
	}
}

func TestCatalogExposesDatabaseAndInfrastructureClients(t *testing.T) {
	want := map[string]string{
		"firebird-isql": "isql-fb",
		"jdbc-query":    "jdbc-query",
		"odbc-isql":     "isql",
		"odbc-iusql":    "iusql",
		"odbcinst":      "odbcinst",
		"tsql":          "tsql",
		"sqlite3":       "sqlite3",
		"redis-cli":     "redis-cli",
		"mongo":         "mongo",
		"ldapsearch":    "ldapsearch",
		"snmpget":       "snmpget",
		"snmpwalk":      "snmpwalk",
		"ipmitool":      "ipmitool",
		"showmount":     "showmount",
		"rpcinfo":       "rpcinfo",
	}
	for name, binary := range want {
		tool, ok := Catalog[name]
		if !ok || tool.Binary != binary {
			t.Errorf("%s catalog entry = %#v, present=%v", name, tool, ok)
		}
	}
}
