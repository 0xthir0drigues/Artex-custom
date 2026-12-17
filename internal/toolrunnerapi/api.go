// Package toolrunnerapi defines the wire contract shared by Artex and the
// isolated Kali tool runner. Keep this package dependency-free so both binaries
// agree on the exact request and response shapes.
package toolrunnerapi

import "sort"

const MaxStdinBytes = 1 << 20

type Tool struct {
	Name        string `json:"name"`
	Binary      string `json:"binary"`
	Description string `json:"description"`
}

var Catalog = map[string]Tool{
	"amass":                {Name: "amass", Binary: "/usr/lib/amass/amass", Description: "Attack-surface and subdomain enumeration"},
	"awk":                  {Name: "awk", Binary: "gawk", Description: "Structured text processing (GNU awk)"},
	"base64":               {Name: "base64", Binary: "base64", Description: "Base64 encoding and decoding"},
	"bbot":                 {Name: "bbot", Binary: "/opt/security-tools/bbot/bin/bbot", Description: "Attack-surface reconnaissance orchestration with dependency installation disabled"},
	"bloodhound-ce-python": {Name: "bloodhound-ce-python", Binary: "bloodhound-ce-python", Description: "Active Directory BloodHound CE Python ingestor"},
	"bloodhound-python":    {Name: "bloodhound-python", Binary: "bloodhound-python", Description: "Active Directory BloodHound Python ingestor"},
	"bloodyad":             {Name: "bloodyad", Binary: "bloodyAD", Description: "Active Directory privilege escalation and ACL management"},
	"certipy-ad":           {Name: "certipy-ad", Binary: "certipy-ad", Description: "Active Directory Certificate Services (AD CS) enumeration and assessment"},
	"curl":                 {Name: "curl", Binary: "curl", Description: "HTTP and protocol client"},
	"cut":                  {Name: "cut", Binary: "cut", Description: "Column-oriented text extraction"},
	"dalfox":               {Name: "dalfox", Binary: "dalfox", Description: "Context-aware XSS candidate discovery and validation"},
	"dig":                  {Name: "dig", Binary: "dig", Description: "DNS query utility"},
	"dirsearch":            {Name: "dirsearch", Binary: "dirsearch", Description: "Web path discovery"},
	"dnsenum":              {Name: "dnsenum", Binary: "dnsenum", Description: "DNS enumeration"},
	"dnsrecon":             {Name: "dnsrecon", Binary: "dnsrecon", Description: "DNS reconnaissance"},
	"egrep":                {Name: "egrep", Binary: "egrep", Description: "Extended regular-expression matching"},
	"enum4linux":           {Name: "enum4linux", Binary: "enum4linux-ng", Description: "SMB/Windows enumeration"},
	"feroxbuster":          {Name: "feroxbuster", Binary: "feroxbuster", Description: "Recursive web content discovery"},
	"ffuf":                 {Name: "ffuf", Binary: "ffuf", Description: "Web fuzzing"},
	"find":                 {Name: "find", Binary: "find", Description: "Workspace file discovery"},
	"firebird-isql":        {Name: "firebird-isql", Binary: "isql-fb", Description: "Firebird database client"},
	"gobuster":             {Name: "gobuster", Binary: "gobuster", Description: "Directory, DNS and virtual-host discovery"},
	"grep":                 {Name: "grep", Binary: "grep", Description: "Text pattern matching"},
	"host":                 {Name: "host", Binary: "host", Description: "DNS lookup utility"},
	"hydra":                {Name: "hydra", Binary: "hydra", Description: "Network authentication testing"},
	"httpx":                {Name: "httpx", Binary: "httpx-toolkit", Description: "ProjectDiscovery HTTP service probing and metadata collection"},
	"ipmitool":             {Name: "ipmitool", Binary: "ipmitool", Description: "IPMI/BMC protocol inspection"},
	"impacket-getnpusers":  {Name: "impacket-getnpusers", Binary: "impacket-GetNPUsers", Description: "Kerberos AS-REP account assessment"},
	"impacket-getuserspns": {Name: "impacket-getuserspns", Binary: "impacket-GetUserSPNs", Description: "Kerberos service-account enumeration"},
	"impacket-lookupsid":   {Name: "impacket-lookupsid", Binary: "impacket-lookupsid", Description: "Windows SID enumeration"},
	"impacket-mssqlclient": {Name: "impacket-mssqlclient", Binary: "impacket-mssqlclient", Description: "Microsoft SQL Server client"},
	"impacket-ntlmrelayx":  {Name: "impacket-ntlmrelayx", Binary: "impacket-ntlmrelayx", Description: "Authorized NTLM relay assessment"},
	"impacket-psexec":      {Name: "impacket-psexec", Binary: "impacket-psexec", Description: "Authorized remote Windows command execution over SMB"},
	"impacket-rpcdump":     {Name: "impacket-rpcdump", Binary: "impacket-rpcdump", Description: "RPC endpoint enumeration"},
	"impacket-samrdump":    {Name: "impacket-samrdump", Binary: "impacket-samrdump", Description: "SAMR account enumeration"},
	"impacket-secretsdump": {Name: "impacket-secretsdump", Binary: "impacket-secretsdump", Description: "Authorized Windows credential material assessment"},
	"impacket-smbexec":     {Name: "impacket-smbexec", Binary: "impacket-smbexec", Description: "Authorized remote Windows command execution over SMB"},
	"impacket-wmiexec":     {Name: "impacket-wmiexec", Binary: "impacket-wmiexec", Description: "Authorized remote Windows command execution over WMI"},
	"jq":                   {Name: "jq", Binary: "jq", Description: "JSON processing"},
	"jdbc-query":           {Name: "jdbc-query", Binary: "jdbc-query", Description: "Generic JDBC connectivity and bounded SQL query client"},
	"jwt-tool":             {Name: "jwt-tool", Binary: "jwt_tool", Description: "JSON Web Token inspection and controlled security testing"},
	"katana":               {Name: "katana", Binary: "katana", Description: "Web crawling and endpoint discovery"},
	"kiterunner":           {Name: "kiterunner", Binary: "kr", Description: "Bounded API route discovery using local wordlists"},
	"ldapsearch":           {Name: "ldapsearch", Binary: "ldapsearch", Description: "LDAP directory query client"},
	"ldeep":                {Name: "ldeep", Binary: "ldeep", Description: "In-depth Active Directory LDAP enumeration"},
	"masscan":              {Name: "masscan", Binary: "masscan", Description: "High-speed TCP port discovery"},
	"md5sum":               {Name: "md5sum", Binary: "md5sum", Description: "MD5 evidence checksum"},
	"mongo":                {Name: "mongo", Binary: "mongo", Description: "MongoDB database client"},
	"mysql":                {Name: "mysql", Binary: "mysql", Description: "MySQL/MariaDB database client"},
	"nc":                   {Name: "nc", Binary: "nc", Description: "TCP/UDP client utility"},
	"netexec":              {Name: "netexec", Binary: "nxc", Description: "Multi-protocol network service enumeration and authorized credential validation"},
	"nikto":                {Name: "nikto", Binary: "nikto", Description: "Web server assessment"},
	"nmap":                 {Name: "nmap", Binary: "nmap", Description: "Network and service discovery"},
	"node":                 {Name: "node", Binary: "node", Description: "Node.js runtime for isolated JavaScript assessment scripts"},
	"nslookup":             {Name: "nslookup", Binary: "nslookup", Description: "DNS lookup utility"},
	"nuclei":               {Name: "nuclei", Binary: "nuclei", Description: "Template-driven vulnerability scanning"},
	"openssl":              {Name: "openssl", Binary: "openssl", Description: "TLS and cryptographic inspection"},
	"odbc-isql":            {Name: "odbc-isql", Binary: "isql", Description: "Interactive ODBC data-source client"},
	"odbc-iusql":           {Name: "odbc-iusql", Binary: "iusql", Description: "Unicode and DSN-less ODBC client"},
	"odbcinst":             {Name: "odbcinst", Binary: "odbcinst", Description: "Inspect installed ODBC drivers and configuration"},
	"ping":                 {Name: "ping", Binary: "ping", Description: "ICMP reachability testing (subject to container capabilities)"},
	"pip3":                 {Name: "pip3", Binary: "pip3", Description: "Install additional Python packages into the isolated runner workspace"},
	"psql":                 {Name: "psql", Binary: "psql", Description: "PostgreSQL database client"},
	"python3":              {Name: "python3", Binary: "python3", Description: "Python 3 for isolated custom assessment scripts; pass - and provide the script through stdin"},
	"redis-cli":            {Name: "redis-cli", Binary: "redis-cli", Description: "Redis protocol client"},
	"rg":                   {Name: "rg", Binary: "rg", Description: "Fast recursive text search"},
	"rpcinfo":              {Name: "rpcinfo", Binary: "rpcinfo", Description: "ONC RPC service discovery"},
	"sed":                  {Name: "sed", Binary: "sed", Description: "Stream text transformation"},
	"sha256sum":            {Name: "sha256sum", Binary: "sha256sum", Description: "SHA-256 evidence checksum"},
	"showmount":            {Name: "showmount", Binary: "showmount", Description: "NFS export discovery"},
	"smbclient":            {Name: "smbclient", Binary: "smbclient", Description: "SMB client and share inspection"},
	"snmpget":              {Name: "snmpget", Binary: "snmpget", Description: "Targeted SNMP object query"},
	"snmpwalk":             {Name: "snmpwalk", Binary: "snmpwalk", Description: "Bounded SNMP tree query"},
	"socat":                {Name: "socat", Binary: "socat", Description: "Bidirectional socket utility"},
	"sort":                 {Name: "sort", Binary: "sort", Description: "Text sorting"},
	"sqlite3":              {Name: "sqlite3", Binary: "sqlite3", Description: "SQLite database client"},
	"sqlmap":               {Name: "sqlmap", Binary: "sqlmap", Description: "SQL injection assessment"},
	"subfinder":            {Name: "subfinder", Binary: "subfinder", Description: "Passive subdomain discovery"},
	"tcpdump":              {Name: "tcpdump", Binary: "tcpdump", Description: "Network packet capture and inspection"},
	"testssl":              {Name: "testssl", Binary: "testssl", Description: "TLS configuration assessment"},
	"tr":                   {Name: "tr", Binary: "tr", Description: "Character translation"},
	"traceroute":           {Name: "traceroute", Binary: "traceroute", Description: "Network path discovery"},
	"tsql":                 {Name: "tsql", Binary: "tsql", Description: "FreeTDS client for TDS-compatible databases"},
	"uniq":                 {Name: "uniq", Binary: "uniq", Description: "Duplicate-line filtering"},
	"wafw00f":              {Name: "wafw00f", Binary: "wafw00f", Description: "Web application firewall identification"},
	"wget":                 {Name: "wget", Binary: "wget", Description: "HTTP/file retrieval"},
	"whatweb":              {Name: "whatweb", Binary: "whatweb", Description: "Web technology fingerprinting"},
	"whois":                {Name: "whois", Binary: "whois", Description: "Registration data lookup"},
	"ysoserial":            {Name: "ysoserial", Binary: "ysoserial", Description: "Generate Java deserialization assessment payloads into a workspace file"},
}

func Tools() []Tool {
	out := make([]Tool, 0, len(Catalog))
	for _, tool := range Catalog {
		out = append(out, tool)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func ToolNames() []string {
	tools := Tools()
	out := make([]string, len(tools))
	for i, tool := range tools {
		out[i] = tool.Name
	}
	return out
}

type StartRequest struct {
	Tool             string   `json:"tool"`
	Args             []string `json:"args"`
	Stdin            string   `json:"stdin,omitempty"`
	TimeoutSeconds   int      `json:"timeout_seconds,omitempty"`
	WorkingDirectory string   `json:"working_directory,omitempty"`
	// ProxyURL and ProxyCAPEM are populated by the trusted Artex host, never by
	// model input. They let network-capable tools share the runtime capture/egress
	// policy even though they execute in the isolated Kali container.
	ProxyURL   string `json:"proxy_url,omitempty"`
	ProxyCAPEM string `json:"proxy_ca_pem,omitempty"`
}

type Job struct {
	ID                   string   `json:"id"`
	Tool                 string   `json:"tool"`
	Args                 []string `json:"args"`
	Status               string   `json:"status"`
	ExitCode             *int     `json:"exit_code,omitempty"`
	Error                string   `json:"error,omitempty"`
	CreatedAt            string   `json:"created_at"`
	StartedAt            string   `json:"started_at,omitempty"`
	FinishedAt           string   `json:"finished_at,omitempty"`
	Output               string   `json:"output,omitempty"`
	OutputBytes          int      `json:"output_bytes"`
	OutputLimited        bool     `json:"output_limited"`
	ArtifactSyncError    string   `json:"artifact_sync_error,omitempty"`
	ArtifactRecoveryPath string   `json:"artifact_recovery_path,omitempty"`
}

func Terminal(status string) bool {
	switch status {
	case "succeeded", "failed", "timed_out", "canceled":
		return true
	default:
		return false
	}
}

type ErrorResponse struct {
	Error string `json:"error"`
}
