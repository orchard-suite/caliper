package terraform

import (
	"net/url"
	"path"
	"strings"
)

// Module names the module a folder's code calls by its source. One in the
// same repository is its folder's path from the repository's root, written
// "./modules/network" so it is never taken for a registry's address. Any
// other is its address with no version, no way in, and no sign-in:
// "example.com/acme/modules//network" or "acme/network/azurerm". Which
// version runs where is another tool's to say.
func Module(dir, source string) string {
	if source == "." || source == ".." || strings.HasPrefix(source, "./") || strings.HasPrefix(source, "../") {
		return Local(path.Join(dir, source))
	}
	if _, rest, forced := strings.Cut(source, "::"); forced {
		source = rest
	}
	source, _, _ = strings.Cut(source, "?")
	where, inside := source, ""
	start := 0
	if i := strings.Index(source, "://"); i >= 0 {
		start = i + len("://")
	}
	if i := strings.Index(source[start:], "//"); i >= 0 {
		where, inside = source[:start+i], strings.Trim(path.Clean(source[start+i+2:]), "/")
	}
	name := strings.TrimPrefix(address(where), "registry.terraform.io/")
	if inside != "" && inside != "." {
		name += "//" + inside
	}
	return name
}

// Local names a module by its folder's path from the repository's root. A
// path that leaves the repository starts with "../".
func Local(dir string) string {
	if dir == "." || dir == ".." || strings.HasPrefix(dir, "../") {
		return dir
	}
	return "./" + dir
}

// address writes the one address of a repository or an archive, however the
// code reaches it: over https or ssh, as git@host:path, or as host/path.
func address(where string) string {
	host, at := "", where
	if u, err := url.Parse(where); err == nil && u.Scheme != "" && u.Host != "" {
		host, at = u.Hostname(), u.Path
	} else if before, after, scp := strings.Cut(where, ":"); scp && !strings.Contains(before, "/") {
		host, at = before[strings.LastIndex(before, "@")+1:], after
	} else if before, after, more := strings.Cut(where, "/"); more && strings.Contains(before, ".") {
		host, at = before, after
	}
	at = strings.TrimSuffix(at, ".git")
	if host == "" {
		return at
	}
	return strings.ToLower(host) + "/" + strings.Trim(at, "/")
}

// Provider names a provider by its address, "hashicorp/azurerm". One with no
// source is HashiCorp's own, as it is to Terraform.
func Provider(name, source string) string {
	if source == "" {
		return "hashicorp/" + strings.ToLower(name)
	}
	source = strings.ToLower(source)
	if !strings.Contains(source, "/") {
		return "hashicorp/" + source
	}
	return strings.TrimPrefix(source, "registry.terraform.io/")
}

// State is where one state is kept, as one name: its backend, then what
// finds the state there, such as "s3/acme-state/network.tfstate". It never
// holds a sign-in.
type State string

// AzureState is the state in one blob of an Azure storage account.
func AzureState(account, container, key string) State {
	return State(strings.Join([]string{"azurerm", account, container, key}, "/"))
}

// stateOf names a state from its backend's plain values, and answers nothing
// when the code does not say all it takes to find the state, or for a
// backend this does not know.
func stateOf(dir, backend string, config map[string]string) State {
	need := func(names ...string) State {
		words := []string{backend}
		for _, n := range names {
			if config[n] == "" {
				return ""
			}
			words = append(words, config[n])
		}
		return State(strings.Join(words, "/"))
	}
	switch backend {
	case "azurerm":
		return need("storage_account_name", "container_name", "key")
	case "s3":
		return need("bucket", "key")
	case "gcs":
		return need("bucket", "prefix")
	case "consul":
		return need("path")
	case "http":
		if config["address"] == "" {
			return ""
		}
		at, _, _ := strings.Cut(config["address"], "?")
		return State("http/" + address(at))
	case "remote":
		if config["hostname"] == "" {
			config["hostname"] = "app.terraform.io"
		}
		return need("hostname", "organization", "workspaces.name")
	case "local":
		at := config["path"]
		if at == "" {
			at = "terraform.tfstate"
		}
		if !path.IsAbs(at) {
			at = path.Join(dir, at)
		}
		return State("local/" + at)
	}
	return ""
}

// RepositoryKey names a repository as the catalog does, by its forge and its
// path there: "github/acme/infra". It answers nothing for a remote on no
// forge the catalog reads.
func RepositoryKey(remote string) string {
	host, at, found := strings.Cut(address(remote), "/")
	if !found || at == "" {
		return ""
	}
	for _, forge := range []string{"github", "gitlab"} {
		if strings.Contains(host, forge) {
			return strings.ToLower(forge + "/" + at)
		}
	}
	return ""
}
