package packaging

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

var foundationAreas = []string{
	"organization",
	"folders",
	"identity-baseline",
	"kms",
	"logging",
	"network",
	"policy",
	"state-home",
	"gateway-identity",
	"hosting-platforms/github/custom-properties",
	"hosting-platforms/github/rulesets",
	"hosting-platforms/github/repository-settings",
}

var foundationAreaProviderPins = map[string][]string{
	"organization":      {`source = "hashicorp/google"`, `version = "= 7.44.0"`},
	"folders":           {`source = "hashicorp/google"`, `version = "= 7.44.0"`},
	"identity-baseline": {`source = "hashicorp/google"`, `version = "= 7.44.0"`},
	"kms":               {`source = "hashicorp/google"`, `version = "= 7.44.0"`},
	"logging":           {`source = "hashicorp/google"`, `version = "= 7.44.0"`},
	"network":           {`source = "hashicorp/google"`, `version = "= 7.44.0"`},
	"policy":            {`source = "hashicorp/google"`, `version = "= 7.44.0"`},
	"state-home":        {`source = "hashicorp/google"`, `version = "= 7.44.0"`},
	// The gateway-identity root is the organization's credential-binding
	// surface: one lane contract spans both the cloud identity side and the
	// hosting-platform side, so it is the one root declaring both providers —
	// each exactly pinned, proven against the pinned provider documentation.
	"gateway-identity":                             {`source = "hashicorp/google"`, `version = "= 7.44.0"`, `source = "integrations/github"`, `version = "= 6.13.0"`},
	"hosting-platforms/github/custom-properties":   {`source = "integrations/github"`, `version = "= 6.13.0"`},
	"hosting-platforms/github/repository-settings": {`source = "integrations/github"`, `version = "= 6.13.0"`},
	"hosting-platforms/github/rulesets":            {`source = "integrations/github"`, `version = "= 6.13.0"`},
}

// bindingManifest mirrors the tenant binding manifest (repo-bindings/v4) for
// the self-consistency proofs of the canonical adoption. The home-side proof
// against the canonical masters is owned by the verify-canonical tool; these
// tests bind the tenant files to the manifest.
type bindingManifest struct {
	SchemaVersion int `json:"schemaVersion"`
	Home          struct {
		Repository string `json:"repository"`
		SHA        string `json:"sha"`
	} `json:"home"`
	Callers []struct {
		File   string `json:"file"`
		Master string `json:"master"`
		SHA256 string `json:"sha256"`
	} `json:"callers"`
	Files struct {
		Lefthook      fileBinding       `json:"lefthook"`
		Gitattributes fileBinding       `json:"gitattributes"`
		Gitignore     gitignoreBinding  `json:"gitignore"`
		Dependabot    dependabotBinding `json:"dependabot"`
	} `json:"files"`
	Codeowners struct {
		Path         string `json:"path"`
		DefaultOwner string `json:"defaultOwner"`
	} `json:"codeowners"`
}

type fileBinding struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// gitignoreBinding mirrors the gitignore topic of the binding manifest: the
// ordered fragment list (the org core always first) plus the hash of the
// rendered governed region.
type gitignoreBinding struct {
	Path      string   `json:"path"`
	Fragments []string `json:"fragments"`
	SHA256    string   `json:"sha256"`
}

// dependabotBinding mirrors the adoption-union dependabot topic of schema v4:
// the managed form carries the ordered fragment list plus the hash of the
// rendered governed file; the unmanaged form carries only a reason and is
// proven by the physical absence of the file.
type dependabotBinding struct {
	Path string `json:"path"`
	// Managed is optional in the union form: its absence is the managed
	// default, proven by the rendered-file hash.
	Managed   *bool    `json:"managed"`
	Fragments []string `json:"fragments"`
	Reason    string   `json:"reason"`
	SHA256    string   `json:"sha256"`
}

func readBindingManifest(t *testing.T) bindingManifest {
	t.Helper()
	var manifest bindingManifest
	if err := json.Unmarshal([]byte(readRepositoryFile(t, "repo-bindings.json")), &manifest); err != nil {
		t.Fatalf("repo-bindings.json is not valid JSON: %v", err)
	}
	if manifest.SchemaVersion != 4 {
		t.Fatalf("the manifest binds schemaVersion %d, want 4", manifest.SchemaVersion)
	}
	if manifest.Home.Repository != "t33n-software/repository-governance" {
		t.Fatalf("the manifest binds home %q", manifest.Home.Repository)
	}
	return manifest
}

// hashRepositoryFile hashes the LF-normalized repository file; the canonical
// .gitattributes makes the checkout LF, and the normalization keeps the
// derivation tolerant as the second line of defense.
func hashRepositoryFile(t *testing.T, path string) string {
	t.Helper()
	normalized := strings.ReplaceAll(readRepositoryFile(t, path), "\r\n", "\n")
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

func TestCanonicalCallersMatchTheBindingManifest(t *testing.T) {
	manifest := readBindingManifest(t)
	want := map[string]string{
		".github/workflows/ci.yml":                    "hosting-platforms/github/workflows/callers/go/ci.yml",
		".github/workflows/codeql.yml":                "hosting-platforms/github/workflows/callers/go/codeql.yml",
		".github/workflows/dependency-review.yml":     "hosting-platforms/github/workflows/callers/shared/dependency-review.yml",
		".github/workflows/canonical-conformance.yml": "hosting-platforms/github/workflows/callers/shared/canonical-conformance.yml",
	}
	if len(manifest.Callers) != len(want) {
		t.Fatalf("the manifest carries %d callers, want %d", len(manifest.Callers), len(want))
	}
	for _, caller := range manifest.Callers {
		master, found := want[caller.File]
		if !found {
			t.Fatalf("the manifest carries an unexpected caller %q", caller.File)
		}
		if caller.Master != master {
			t.Fatalf("caller %q binds master %q, want %q", caller.File, caller.Master, master)
		}
		if hash := hashRepositoryFile(t, caller.File); hash != caller.SHA256 {
			t.Fatalf("the tenant caller %s hashes to %s, want the bound %s", caller.File, hash, caller.SHA256)
		}
		content := readRepositoryFile(t, caller.File)
		if !strings.Contains(content, "uses: "+manifest.Home.Repository+"/.github/workflows/reusable-") {
			t.Fatalf("the tenant caller %s does not reference a home payload", caller.File)
		}
		if !strings.Contains(content, "@"+manifest.Home.SHA) {
			t.Fatalf("the tenant caller %s does not pin the bound home SHA", caller.File)
		}
		if !strings.Contains(content, `branches: [main, develop, "release/**", "support/**"]`) {
			t.Fatalf("the tenant caller %s does not cover every shared line", caller.File)
		}
	}
}

func TestCanonicalFileFamilyMatchesTheBindingManifest(t *testing.T) {
	manifest := readBindingManifest(t)
	for _, topic := range []fileBinding{
		manifest.Files.Lefthook,
		manifest.Files.Gitattributes,
	} {
		if hash := hashRepositoryFile(t, topic.Path); hash != topic.SHA256 {
			t.Fatalf("the canonical file %s hashes to %s, want the bound %s", topic.Path, hash, topic.SHA256)
		}
	}
	// The dependabot topic is the adoption-union form: the managed binding is
	// proven by the byte hash of the rendered governed file; the unmanaged
	// form is proven by the physical absence of the file at the bound path.
	if manifest.Files.Dependabot.Managed == nil || *manifest.Files.Dependabot.Managed {
		if hash := hashRepositoryFile(t, manifest.Files.Dependabot.Path); hash != manifest.Files.Dependabot.SHA256 {
			t.Fatalf("the canonical file %s hashes to %s, want the bound %s", manifest.Files.Dependabot.Path, hash, manifest.Files.Dependabot.SHA256)
		}
	} else if _, err := os.Stat(repositoryPath(filepath.FromSlash(manifest.Files.Dependabot.Path))); !os.IsNotExist(err) {
		t.Fatalf("the unmanaged dependabot binding must carry no file at %s", manifest.Files.Dependabot.Path)
	}
	// The gitignore topic is governed-region mode in the home verifier: the
	// rendered region — the generated header naming the bound fragments and
	// the home pin, the fragment contents with their generated source headers
	// and exactly one project-block mark — is a verbatim prefix of the tenant
	// file and hashes to the bound value; project additions live below the
	// mark.
	gitignore := readRepositoryFile(t, manifest.Files.Gitignore.Path)
	header := "# canonical: gitignore " + strings.Join(manifest.Files.Gitignore.Fragments, " + ") + " @ " + manifest.Home.SHA + " — governed region, do not edit\n"
	if !strings.HasPrefix(gitignore, header) {
		t.Fatal("the gitignore does not carry the generated header naming the bound fragments and the home pin")
	}
	const projectBlockMark = "# -- project additions below this line --"
	if strings.Count(gitignore, projectBlockMark) != 1 {
		t.Fatal("the gitignore does not carry exactly one project-block mark")
	}
	region := strings.SplitN(gitignore, projectBlockMark+"\n", 2)[0] + projectBlockMark + "\n"
	regionSum := sha256.Sum256([]byte(strings.ReplaceAll(region, "\r\n", "\n")))
	if hex.EncodeToString(regionSum[:]) != manifest.Files.Gitignore.SHA256 {
		t.Fatal("the rendered governed region does not hash to the bound value")
	}
	for _, owned := range []string{
		"**/.terraform/",
		"*.tfstate",
		"*.tfvars",
	} {
		if !strings.Contains(gitignore, owned) {
			t.Fatalf("the gitignore governed region does not carry the canonical pattern %q", owned)
		}
	}
	// The bound opentofu/lockfiles-committed fragment converges the lockfile
	// policy on committed: no lockfile ignore pattern survives as a pattern
	// line anywhere in the file.
	for _, dropped := range []string{
		"*/.terraform.lock.hcl",
		"hosting-platforms/**/.terraform.lock.hcl",
	} {
		for _, line := range strings.Split(gitignore, "\n") {
			if line == dropped {
				t.Fatalf("the gitignore still carries the lockfile ignore pattern %q; the bound policy is committed", dropped)
			}
		}
	}

	codeowners := readRepositoryFile(t, manifest.Codeowners.Path)
	if !strings.Contains(codeowners, "* "+manifest.Codeowners.DefaultOwner) {
		t.Fatalf("the ownership file does not bind the default owner %q", manifest.Codeowners.DefaultOwner)
	}
}

func TestConformanceWorkflowBindsTheVerifier(t *testing.T) {
	manifest := readBindingManifest(t)
	content := readRepositoryFile(t, ".github/workflows/canonical-conformance.yml")
	for _, required := range []string{
		"permissions: {}",
		"name: Canonical conformance",
		"uses: " + manifest.Home.Repository + "/.github/workflows/reusable-canonical-conformance.yml@" + manifest.Home.SHA,
		`branches: [main, develop, "release/**", "support/**"]`,
	} {
		if !strings.Contains(content, required) {
			t.Fatalf("the canonical conformance workflow does not contain %q", required)
		}
	}
}

func TestCapabilityPackDeclarationBindsTheOpenTofuGates(t *testing.T) {
	quality := readRepositoryFile(t, "git-governance.quality.json")
	for _, required := range []string{
		`"schemaVersion": 4`,
		`"extends"`,
		`"opentofu@1"`,
	} {
		if !strings.Contains(quality, required) {
			t.Fatalf("git-governance.quality.json does not contain %q", required)
		}
	}

	// The pack contract in the shared-kernel registry is the single OpenTofu
	// contract; the duplicated repository-local convention document is removed.
	if _, err := os.Stat(repositoryPath("docs", "conventions", "infrastructure-as-code", "OPENTOFU-ENGINE-CONVENTION.md")); !os.IsNotExist(err) {
		t.Fatal("the duplicated OpenTofu convention document must not exist; the pack contract is the single contract")
	}

	// The canonical CI caller carries no repository-local OpenTofu setup: the
	// pack provisions the engine through its digest- and signature-bound
	// recipe in the constant provisioning seam of the payload.
	ci := readRepositoryFile(t, ".github/workflows/ci.yml")
	for _, forbidden := range []string{"setup-opentofu", "tofu_version", "OPENTOFU_ENFORCE_GPG_VALIDATION"} {
		if strings.Contains(ci, forbidden) {
			t.Fatalf("the canonical CI caller carries the repository-local OpenTofu setup %q; provisioning is pack-owned", forbidden)
		}
	}

	// The OpenTofu gates are pack-owned and run in the canonical quality lane;
	// no repo-local gate chain copy exists that could carry them.
	for _, chainCopy := range []string{"cmd/build", "cmd/check-coverage"} {
		if _, err := os.Stat(repositoryPath(filepath.FromSlash(chainCopy))); !os.IsNotExist(err) {
			t.Fatalf("the repo-local gate chain copy %s must not exist; the gates are pack-owned or canonical", chainCopy)
		}
	}
}

func TestOrganizationRulesetAdoptionHasNoLocalLegacyDefinitions(t *testing.T) {
	if _, err := os.Stat(repositoryPath("docs", "hosting-platforms")); !os.IsNotExist(err) {
		t.Fatalf("legacy ruleset location must not exist")
	}

	conventions := readRepositoryFile(t, filepath.Join("docs", "conventions", "hosting-platforms", "github", "rule-sets", "README.md"))
	for _, required := range []string{
		"git-governance",
		"quality-gates=linux-only",
		"~ALL",
	} {
		if !strings.Contains(conventions, required) {
			t.Fatalf("rule-set conventions README does not contain %q", required)
		}
	}
}

func TestGovernanceDocumentationPreservesCoreInstanceAndTenantBoundaries(t *testing.T) {
	for _, path := range []string{
		"README.md",
		"docs/architecture/ADR-0001-DEVELOPER-PLATFORM-INFRASTRUCTURE.md",
		"docs/development/VERIFICATION.md",
	} {
		content := strings.ToLower(readRepositoryFile(t, path))
		for _, required := range []string{"core", "instance", "tenant"} {
			if !strings.Contains(content, required) {
				t.Fatalf("%s does not document %q boundary", path, required)
			}
		}
	}

	adr := readRepositoryFile(t, "docs/architecture/ADR-0001-DEVELOPER-PLATFORM-INFRASTRUCTURE.md")
	for _, required := range []string{
		"never contains concrete organization",
		"never contains tenant",
		"organization",
		"folders",
		"identity-baseline",
		"kms",
		"logging",
		"network",
		"policy",
	} {
		if !strings.Contains(adr, required) {
			t.Fatalf("ADR does not contain %q", required)
		}
	}
}

func TestOrganizationNodeCoverageIsDocumented(t *testing.T) {
	documents := map[string]string{
		"ADR":                    readRepositoryFile(t, "docs/architecture/ADR-0001-DEVELOPER-PLATFORM-INFRASTRUCTURE.md"),
		"organization/README.md": readRepositoryFile(t, filepath.Join("organization", "README.md")),
	}
	for name, content := range documents {
		normalized := normalizeWhitespace(content)
		for _, required := range []string{
			"canonical standard",
			"drop out",
			"optionally possible",
			"migrated",
			"retrofitted",
		} {
			if !strings.Contains(normalized, required) {
				t.Fatalf("%s does not document the organization node contract token %q", name, required)
			}
		}
	}
}

func TestFoundationAreaLayoutIsComplete(t *testing.T) {
	areaFiles := []string{"main.tf", "variables.tf", "outputs.tf", "versions.tf", "README.md"}
	for _, area := range foundationAreas {
		for _, file := range areaFiles {
			path := repositoryPath(area, file)
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("missing foundation area file %q: %v", path, err)
			}
		}
		readme := readRepositoryFile(t, filepath.Join(area, "README.md"))
		if !strings.Contains(readme, "## Boundary") {
			t.Fatalf("%s/README.md does not document its boundary", area)
		}
	}
}

func TestCoreContainsNoConcreteBindings(t *testing.T) {
	forbiddenContent := []string{
		"cybert33n",
		"t33n-software",
		"git-governance",
		"europe-west3",
		"937088974261",
		"1065293691137",
		"1007556997805",
		"346339887743",
		"01c36d",
	}
	// The governed adoption surface is exempt from the organization-coordinate
	// scan: the canonical callers and the conformance lane reference the home
	// coordinate, the binding manifest records the home pin, lefthook.yml names
	// the governed Git toolchain binary, the rule-sets conventions README names
	// the canonical organization source of truth for the GitHub rule-sets,
	// TRACEABILITY.md records this repository's own governed decisions, and the
	// license-hub onboarding values name this repository's own canonical source
	// coordinate under the digest-locked, byte-verified render contract — source
	// and tool references, not organization or tenant bindings of this core.
	governedReferenceExempt := []string{
		".github/workflows/ci.yml",
		".github/workflows/codeql.yml",
		".github/workflows/dependency-review.yml",
		".github/workflows/canonical-conformance.yml",
		"repo-bindings.json",
		"docs/conventions/hosting-platforms/github/rule-sets/README.md",
		"docs/TRACEABILITY.md",
		"lefthook.yml",
		"license.values.json",
	}
	for _, path := range repositoryFiles(t, []string{".tf", ".yml", ".yaml", ".json", ".md"}) {
		slashed := filepath.ToSlash(path)
		exempt := false
		for _, exemptPath := range governedReferenceExempt {
			if strings.HasSuffix(slashed, exemptPath) {
				exempt = true
				break
			}
		}
		if exempt {
			continue
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile(%q) error = %v", path, err)
		}
		lowered := strings.ToLower(string(content))
		for _, forbidden := range forbiddenContent {
			if strings.Contains(lowered, forbidden) {
				t.Fatalf("%s contains concrete binding %q; the core never carries organization or tenant values", path, forbidden)
			}
		}
	}

	for _, path := range repositoryFiles(t, []string{".tf"}) {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile(%q) error = %v", path, err)
		}
		for _, forbidden := range []string{"?ref=main", "?ref=develop", "latest"} {
			if strings.Contains(string(content), forbidden) {
				t.Fatalf("%s contains mutable reference %q", path, forbidden)
			}
		}
	}
}

func TestOpenTofuPinsAreExactAndConsistent(t *testing.T) {
	for _, area := range foundationAreas {
		versions := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "versions.tf")))
		providerPins, ok := foundationAreaProviderPins[area]
		if !ok {
			t.Fatalf("no provider pin contract registered for foundation area %q", area)
		}
		for _, required := range append([]string{`required_version = "= 1.13.2"`}, providerPins...) {
			if !strings.Contains(versions, required) {
				t.Fatalf("%s/versions.tf does not contain exact pin %q", area, required)
			}
		}
		for _, forbidden := range []string{"~>", ">="} {
			if strings.Contains(versions, forbidden) {
				t.Fatalf("%s/versions.tf contains non-exact constraint %q", area, forbidden)
			}
		}
	}
}

// TestStateHomeAreaBindsTheDualFortressForm binds the state-home area to the
// dual fortress final form: the engine-layer encryption block, the gcs
// backend block referencing the foundation state-home entry with the
// state-key grammar prefix and no backend-side encryption options, the bucket
// hardening, the operator data plane and the operator bucket metadata read
// surface (the purpose-bound minimal role reference) in main.tf, the
// instance-binding validations in variables.tf and the documentation surface.
func TestStateHomeAreaBindsTheDualFortressForm(t *testing.T) {
	area := "state-home"

	versions := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "versions.tf")))
	for _, required := range []string{
		`key_provider "gcp_kms" "main"`,
		`kms_encryption_key = var.state_encryption_key`,
		`key_length = 32`,
		`encrypted_metadata_alias = "state-encryption"`,
		`method "aes_gcm" "main"`,
		`keys = key_provider.gcp_kms.main`,
		`state { method = method.aes_gcm.main enforced = true`,
		`plan { method = method.aes_gcm.main enforced = true`,
		`remote_state_data_sources { default { method = method.aes_gcm.main`,
	} {
		if !strings.Contains(versions, required) {
			t.Fatalf("%s/versions.tf does not bind the dual fortress engine-layer form %q", area, required)
		}
	}
	// The final form: exactly one backend block, of type gcs, referencing the
	// state-home entry keyed exactly "foundation" with the state-key grammar
	// prefix identifying exactly this root — and never a backend-side
	// encryption option, because the client-side engine layer is the control
	// and the bucket CMEK is the provider layer.
	rawVersions := readRepositoryFile(t, filepath.Join(area, "versions.tf"))
	code := hclCodeMask(rawVersions)
	backendSites := keywordSites(rawVersions, code, "backend")
	if len(backendSites) != 1 {
		t.Fatalf("%s/versions.tf must carry exactly one backend block, found %d", area, len(backendSites))
	}
	label, after := hclLabel(rawVersions, backendSites[0]+len("backend"))
	if label != "gcs" {
		t.Fatalf("%s/versions.tf carries the backend type %q, want gcs", area, label)
	}
	body := blockBody(rawVersions, code, after)
	backendBody := rawVersions[body[0]:body[1]]
	for _, required := range []string{
		`bucket = var.state_homes["foundation"].bucket_name`,
		`prefix = "state-home"`,
	} {
		if !strings.Contains(backendBody, required) {
			t.Fatalf("%s/versions.tf backend block does not bind %q", area, required)
		}
	}
	for _, forbidden := range []string{"encryption_key", "kms_encryption_key"} {
		if strings.Contains(backendBody, forbidden) {
			t.Fatalf("%s/versions.tf backend block carries the backend encryption option %q; the client-side engine layer is the control", area, forbidden)
		}
	}

	main := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "main.tf")))
	for _, required := range []string{
		`resource "google_storage_bucket" "state_homes"`,
		`for_each = var.state_homes`,
		`uniform_bucket_level_access = true`,
		`public_access_prevention = "enforced"`,
		`versioning { enabled = true }`,
		`encryption { default_kms_key_name = each.value.cmek_key_name }`,
		`resource "google_storage_bucket_iam_member" "operators"`,
		`role = "roles/storage.objectAdmin"`,
		`resource "google_storage_bucket_iam_member" "operator_metadata_read"`,
		`for_each = local.operator_bindings`,
		`state_home_bucket_metadata_read_role_id = "stateHomeBucketMetadataRead"`,
		`role = "projects/${var.state_homes[each.value.identity].project_id}/roles/${local.state_home_bucket_metadata_read_role_id}"`,
	} {
		if !strings.Contains(main, required) {
			t.Fatalf("%s/main.tf does not bind the state-home form %q", area, required)
		}
	}
	for _, forbidden := range []string{`lifecycle_rule`, `retention_policy`, `roles/storage.admin`, `roles/storage.legacyBucketOwner`, `roles/storage.legacyBucketReader`, `roles/storage.bucketViewer`} {
		if strings.Contains(main, forbidden) {
			t.Fatalf("%s/main.tf carries the forbidden form %q; a state bucket is the recovery root, never an archive, and the area grants exactly the object-admin role and the purpose-bound minimal metadata-read role", area, forbidden)
		}
	}

	variables := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "variables.tf")))
	for _, required := range []string{
		`variable "state_encryption_key"`,
		`variable "state_homes"`,
		`^projects/[^/]+/locations/[^/]+/keyRings/[^/]+/cryptoKeys/[^/]+$`,
		`home.cmek_key_name != var.state_encryption_key`,
		`element(split("/", home.cmek_key_name), 3) == home.location`,
		`length(var.state_homes) > 0`,
		`contains(keys(var.state_homes), "foundation")`,
		`length(distinct(`,
		`length(home.operator_members) > 0`,
	} {
		if !strings.Contains(variables, required) {
			t.Fatalf("%s/variables.tf does not bind the instance-binding form %q", area, required)
		}
	}
	// The organization instance supplies every concrete value; the core
	// never presets one.
	if strings.Contains(variables, "default") {
		t.Fatalf("%s/variables.tf carries a preset value; the organization instance supplies every concrete value", area)
	}

	readme := readRepositoryFile(t, filepath.Join(area, "README.md"))
	for _, required := range []string{"## Boundary", "dual fortress", "## State backend", "migrate-state", "foundation", "stateHomeBucketMetadataRead"} {
		if !strings.Contains(readme, required) {
			t.Fatalf("%s/README.md does not document %q", area, required)
		}
	}
}

// TestFoldersAreaBindsTheBackendAndPlacementForm binds the folders area to
// its engine-managed surface form: the state backend consumption blocks, the
// folder hierarchy, the folder IAM member surface and the project placement
// surface with the exactly-one-parent wiring, plus the fail-closed
// instance-binding validations in variables.tf.
func TestFoldersAreaBindsTheBackendAndPlacementForm(t *testing.T) {
	area := "folders"

	versions := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "versions.tf")))
	for _, required := range []string{
		`key_provider "gcp_kms" "main"`,
		`kms_encryption_key = var.state_encryption_key`,
		`key_length = 32`,
		`encrypted_metadata_alias = "state-encryption"`,
		`method "aes_gcm" "main"`,
		`keys = key_provider.gcp_kms.main`,
		`state { method = method.aes_gcm.main enforced = true`,
		`plan { method = method.aes_gcm.main enforced = true`,
		`remote_state_data_sources { default { method = method.aes_gcm.main`,
	} {
		if !strings.Contains(versions, required) {
			t.Fatalf("%s/versions.tf does not bind the dual fortress engine-layer form %q", area, required)
		}
	}
	// The consumption form: exactly one backend block, of type gcs,
	// referencing the instance-bound foundation state-home bucket with the
	// state-key grammar prefix identifying exactly this root.
	rawVersions := readRepositoryFile(t, filepath.Join(area, "versions.tf"))
	code := hclCodeMask(rawVersions)
	backendSites := keywordSites(rawVersions, code, "backend")
	if len(backendSites) != 1 {
		t.Fatalf("%s/versions.tf must carry exactly one backend block, found %d", area, len(backendSites))
	}
	label, after := hclLabel(rawVersions, backendSites[0]+len("backend"))
	if label != "gcs" {
		t.Fatalf("%s/versions.tf carries the backend type %q, want gcs", area, label)
	}
	body := blockBody(rawVersions, code, after)
	backendBody := rawVersions[body[0]:body[1]]
	for _, required := range []string{
		`bucket = var.state_bucket_name`,
		`prefix = "folders"`,
	} {
		if !strings.Contains(backendBody, required) {
			t.Fatalf("%s/versions.tf backend block does not bind %q", area, required)
		}
	}

	main := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "main.tf")))
	for _, required := range []string{
		`resource "google_folder" "hierarchy"`,
		`for_each = var.folders`,
		`display_name = each.value.display_name`,
		`parent = each.value.parent`,
		`resource "google_folder_iam_member" "plane"`,
		`for_each = var.folder_iam_members`,
		`folder = google_folder.hierarchy[each.value.folder].name`,
		`role = each.value.role`,
		`member = each.value.member`,
		`resource "google_project" "placed"`,
		`for_each = var.projects`,
		`project_id = each.value.project_id`,
		`name = each.value.name`,
		`billing_account = each.value.billing_account`,
		`labels = each.value.labels`,
		`org_id = can(regex("^organizations/[0-9]+$", each.value.parent)) ? regex("^organizations/([0-9]+)$", each.value.parent)[0] : null`,
		`folder_id = can(regex("^folders/[0-9]+$", each.value.parent)) ? regex("^folders/([0-9]+)$", each.value.parent)[0] : null`,
	} {
		if !strings.Contains(main, required) {
			t.Fatalf("%s/main.tf does not bind the folders area form %q", area, required)
		}
	}

	variables := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "variables.tf")))
	for _, required := range []string{
		`length(var.folders) > 0`,
		`length(var.folder_iam_members) > 0`,
		`length(var.projects) > 0`,
		`^(organizations|folders)/[0-9]+$`,
		`^roles/[^ ]+$`,
		`^(user|serviceAccount|group|domain):[^ ]+$`,
		`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`,
		`^[0-9A-F]+-[0-9A-F]+-[0-9A-F]+$`,
	} {
		if !strings.Contains(variables, required) {
			t.Fatalf("%s/variables.tf does not bind the fail-closed validation form %q", area, required)
		}
	}
}

// TestOrganizationAreaBindsTheBackendAndIamMemberForm binds the organization
// area to the first governed change form: the gcs backend block referencing
// the instance-bound foundation state-home bucket with the state-key grammar
// prefix and no backend-side encryption options, the client-side
// engine-layer encryption block of the dual fortress standard, the
// engine-managed organization IAM member surface (the standing interim
// carrier binding of the organization-plane mutation class is the
// engine-managed surface whose future retirement runs through the engine),
// and the instance-binding validations in variables.tf.
func TestOrganizationAreaBindsTheBackendAndIamMemberForm(t *testing.T) {
	area := "organization"

	versions := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "versions.tf")))
	for _, required := range []string{
		`key_provider "gcp_kms" "main"`,
		`kms_encryption_key = var.state_encryption_key`,
		`key_length = 32`,
		`encrypted_metadata_alias = "state-encryption"`,
		`method "aes_gcm" "main"`,
		`keys = key_provider.gcp_kms.main`,
		`state { method = method.aes_gcm.main enforced = true`,
		`plan { method = method.aes_gcm.main enforced = true`,
		`remote_state_data_sources { default { method = method.aes_gcm.main`,
	} {
		if !strings.Contains(versions, required) {
			t.Fatalf("%s/versions.tf does not bind the dual fortress engine-layer form %q", area, required)
		}
	}
	// The final form: exactly one backend block, of type gcs, referencing the
	// instance-bound foundation state-home bucket with the state-key grammar
	// prefix identifying exactly this root — and never a backend-side
	// encryption option, because the client-side engine layer is the control.
	rawVersions := readRepositoryFile(t, filepath.Join(area, "versions.tf"))
	code := hclCodeMask(rawVersions)
	backendSites := keywordSites(rawVersions, code, "backend")
	if len(backendSites) != 1 {
		t.Fatalf("%s/versions.tf must carry exactly one backend block, found %d", area, len(backendSites))
	}
	label, after := hclLabel(rawVersions, backendSites[0]+len("backend"))
	if label != "gcs" {
		t.Fatalf("%s/versions.tf carries the backend type %q, want gcs", area, label)
	}
	body := blockBody(rawVersions, code, after)
	backendBody := rawVersions[body[0]:body[1]]
	for _, required := range []string{
		`bucket = var.state_bucket_name`,
		`prefix = "organization"`,
	} {
		if !strings.Contains(backendBody, required) {
			t.Fatalf("%s/versions.tf backend block does not bind %q", area, required)
		}
	}
	for _, forbidden := range []string{"encryption_key", "kms_encryption_key"} {
		if strings.Contains(backendBody, forbidden) {
			t.Fatalf("%s/versions.tf backend block carries the backend encryption option %q; the client-side engine layer is the control", area, forbidden)
		}
	}

	main := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "main.tf")))
	for _, required := range []string{
		`resource "google_organization_iam_member" "organization_plane"`,
		`for_each = var.organization_iam_members`,
		`org_id = var.organization_id`,
		`role = each.value.role`,
		`member = each.value.member`,
	} {
		if !strings.Contains(main, required) {
			t.Fatalf("%s/main.tf does not bind the organization IAM member form %q", area, required)
		}
	}

	variables := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "variables.tf")))
	for _, required := range []string{
		`variable "organization_id"`,
		`variable "state_bucket_name"`,
		`variable "state_encryption_key"`,
		`variable "organization_iam_members"`,
		`can(regex("^[0-9]+$", var.organization_id))`,
		`^projects/[^/]+/locations/[^/]+/keyRings/[^/]+/cryptoKeys/[^/]+$`,
		`length(var.organization_iam_members) > 0`,
		`^(user|serviceAccount|group|domain):[^ ]+$`,
	} {
		if !strings.Contains(variables, required) {
			t.Fatalf("%s/variables.tf does not bind the instance-binding form %q", area, required)
		}
	}
	// The organization instance supplies every concrete value; the core
	// never presets one.
	if strings.Contains(variables, "default") {
		t.Fatalf("%s/variables.tf carries a preset value; the organization instance supplies every concrete value", area)
	}

	readme := readRepositoryFile(t, filepath.Join(area, "README.md"))
	for _, required := range []string{"## Boundary", "## State backend", "## Verification", "organization IAM member"} {
		if !strings.Contains(readme, required) {
			t.Fatalf("%s/README.md does not document %q", area, required)
		}
	}
}

// TestIdentityBaselineAreaBindsTheBackendAndGroupForm binds the identity
// baseline area to its first governed change form: the gcs backend block
// referencing the instance-bound foundation state-home bucket with the
// state-key grammar prefix and no backend-side encryption options, the
// client-side engine-layer encryption block of the dual fortress standard,
// the engine-managed organization-level Cloud Identity group surface (the
// engine is the sole birth and mutation channel of the group objects; the
// membership administration stays on the organization identity plane and
// never touches a binding) in the platform group birth mechanics — the base
// type label is composed always and the security label additionally through
// the merge form, because the platform rejects the direct security label
// specification in the create request and the one-way ratchet makes the
// added label immutable — and the fail-closed instance-binding validations
// in variables.tf.
func TestIdentityBaselineAreaBindsTheBackendAndGroupForm(t *testing.T) {
	area := "identity-baseline"

	versions := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "versions.tf")))
	for _, required := range []string{
		`key_provider "gcp_kms" "main"`,
		`kms_encryption_key = var.state_encryption_key`,
		`key_length = 32`,
		`encrypted_metadata_alias = "state-encryption"`,
		`method "aes_gcm" "main"`,
		`keys = key_provider.gcp_kms.main`,
		`state { method = method.aes_gcm.main enforced = true`,
		`plan { method = method.aes_gcm.main enforced = true`,
		`remote_state_data_sources { default { method = method.aes_gcm.main`,
	} {
		if !strings.Contains(versions, required) {
			t.Fatalf("%s/versions.tf does not bind the dual fortress engine-layer form %q", area, required)
		}
	}
	// The consumption form: exactly one backend block, of type gcs,
	// referencing the instance-bound foundation state-home bucket with the
	// state-key grammar prefix identifying exactly this root.
	rawVersions := readRepositoryFile(t, filepath.Join(area, "versions.tf"))
	code := hclCodeMask(rawVersions)
	backendSites := keywordSites(rawVersions, code, "backend")
	if len(backendSites) != 1 {
		t.Fatalf("%s/versions.tf must carry exactly one backend block, found %d", area, len(backendSites))
	}
	label, after := hclLabel(rawVersions, backendSites[0]+len("backend"))
	if label != "gcs" {
		t.Fatalf("%s/versions.tf carries the backend type %q, want gcs", area, label)
	}
	body := blockBody(rawVersions, code, after)
	backendBody := rawVersions[body[0]:body[1]]
	for _, required := range []string{
		`bucket = var.state_bucket_name`,
		`prefix = "identity-baseline"`,
	} {
		if !strings.Contains(backendBody, required) {
			t.Fatalf("%s/versions.tf backend block does not bind %q", area, required)
		}
	}
	for _, forbidden := range []string{"encryption_key", "kms_encryption_key"} {
		if strings.Contains(backendBody, forbidden) {
			t.Fatalf("%s/versions.tf backend block carries the backend encryption option %q; the client-side engine layer is the control", area, forbidden)
		}
	}

	main := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "main.tf")))
	for _, required := range []string{
		`resource "google_cloud_identity_group" "groups"`,
		`for_each = var.identity_baseline_groups`,
		`display_name = each.value.display_name`,
		`parent = each.value.parent`,
		`group_key { id = each.value.group_address }`,
		`labels = merge(`,
		`{ "cloudidentity.googleapis.com/groups.discussion_forum" = "" },`,
		`each.value.security ? { "cloudidentity.googleapis.com/groups.security" = "" } : {}`,
		`"cloudidentity.googleapis.com/groups.discussion_forum"`,
		`initial_group_config = each.value.initial_group_config`,
		`lifecycle { ignore_changes = [initial_group_config] }`,
	} {
		if !strings.Contains(main, required) {
			t.Fatalf("%s/main.tf does not bind the identity baseline group form %q", area, required)
		}
	}

	variables := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "variables.tf")))
	for _, required := range []string{
		`variable "state_bucket_name"`,
		`variable "state_encryption_key"`,
		`variable "identity_baseline_groups"`,
		`^projects/[^/]+/locations/[^/]+/keyRings/[^/]+/cryptoKeys/[^/]+$`,
		`length(var.identity_baseline_groups) > 0`,
		`^customers/[A-Za-z0-9]+$`,
		`^(INITIAL_GROUP_CONFIG_UNSPECIFIED|WITH_INITIAL_OWNER|EMPTY)$`,
		`length(group.description) > 0 && length(group.description) <= 4096`,
	} {
		if !strings.Contains(variables, required) {
			t.Fatalf("%s/variables.tf does not bind the fail-closed validation form %q", area, required)
		}
	}
	// The organization instance supplies every concrete value; the core
	// never presets one.
	if strings.Contains(variables, "default") {
		t.Fatalf("%s/variables.tf carries a preset value; the organization instance supplies every concrete value", area)
	}

	readme := readRepositoryFile(t, filepath.Join(area, "README.md"))
	for _, required := range []string{"## Boundary", "## State backend", "## Verification", "identity plane", "group", "two-phase", "immutable"} {
		if !strings.Contains(readme, required) {
			t.Fatalf("%s/README.md does not document %q", area, required)
		}
	}
}

// TestKmsAreaBindsTheBackendAndCryptoKeyForm binds the kms area to its first
// governed change form: the gcs backend block referencing the instance-bound
// foundation state-home bucket with the state-key grammar prefix and no
// backend-side encryption options, the client-side engine-layer encryption
// block of the dual fortress standard, the engine-managed key ring surface
// with the fail-closed prevent-destroy lifecycle (the platform never deletes
// a key ring, so a destroy would silently unmanage the ring while the live
// object survives), the engine-managed crypto key surface with the explicit
// per-key purpose, version template and schedules and the provider-native
// deletion policy pinned to PREVENT (a state-encryption key's destruction
// renders every artifact encrypted with it irrecoverable), the engine-
// managed crypto key IAM member surface, and the fail-closed
// instance-binding validations in variables.tf.
func TestKmsAreaBindsTheBackendAndCryptoKeyForm(t *testing.T) {
	area := "kms"

	versions := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "versions.tf")))
	for _, required := range []string{
		`key_provider "gcp_kms" "main"`,
		`kms_encryption_key = var.state_encryption_key`,
		`key_length = 32`,
		`encrypted_metadata_alias = "state-encryption"`,
		`method "aes_gcm" "main"`,
		`keys = key_provider.gcp_kms.main`,
		`state { method = method.aes_gcm.main enforced = true`,
		`plan { method = method.aes_gcm.main enforced = true`,
		`remote_state_data_sources { default { method = method.aes_gcm.main`,
	} {
		if !strings.Contains(versions, required) {
			t.Fatalf("%s/versions.tf does not bind the dual fortress engine-layer form %q", area, required)
		}
	}
	// The consumption form: exactly one backend block, of type gcs,
	// referencing the instance-bound foundation state-home bucket with the
	// state-key grammar prefix identifying exactly this root — and never a
	// backend-side encryption option, because the client-side engine layer
	// is the control.
	rawVersions := readRepositoryFile(t, filepath.Join(area, "versions.tf"))
	code := hclCodeMask(rawVersions)
	backendSites := keywordSites(rawVersions, code, "backend")
	if len(backendSites) != 1 {
		t.Fatalf("%s/versions.tf must carry exactly one backend block, found %d", area, len(backendSites))
	}
	label, after := hclLabel(rawVersions, backendSites[0]+len("backend"))
	if label != "gcs" {
		t.Fatalf("%s/versions.tf carries the backend type %q, want gcs", area, label)
	}
	body := blockBody(rawVersions, code, after)
	backendBody := rawVersions[body[0]:body[1]]
	for _, required := range []string{
		`bucket = var.state_bucket_name`,
		`prefix = "kms"`,
	} {
		if !strings.Contains(backendBody, required) {
			t.Fatalf("%s/versions.tf backend block does not bind %q", area, required)
		}
	}
	for _, forbidden := range []string{"encryption_key", "kms_encryption_key"} {
		if strings.Contains(backendBody, forbidden) {
			t.Fatalf("%s/versions.tf backend block carries the backend encryption option %q; the client-side engine layer is the control", area, forbidden)
		}
	}

	main := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "main.tf")))
	for _, required := range []string{
		`resource "google_kms_key_ring" "key_rings"`,
		`for_each = var.kms_key_rings`,
		`name = each.key`,
		`location = each.value.location`,
		`project = each.value.project`,
		`lifecycle { prevent_destroy = true }`,
		`resource "google_kms_crypto_key" "crypto_keys"`,
		`for_each = var.kms_crypto_keys`,
		`name = each.value.name`,
		`key_ring = google_kms_key_ring.key_rings[each.value.key_ring].id`,
		`purpose = each.value.purpose`,
		`rotation_period = each.value.rotation_period`,
		`destroy_scheduled_duration = each.value.destroy_scheduled_duration`,
		`labels = each.value.labels`,
		`version_template { algorithm = each.value.version_template.algorithm protection_level = each.value.version_template.protection_level }`,
		`deletion_policy = "PREVENT"`,
		`lifecycle { ignore_changes = [destroy_scheduled_duration] }`,
		`resource "google_kms_crypto_key_iam_member" "members"`,
		`for_each = var.kms_crypto_key_iam_members`,
		`crypto_key_id = google_kms_crypto_key.crypto_keys[each.value.crypto_key].id`,
		`role = each.value.role`,
		`member = each.value.member`,
	} {
		if !strings.Contains(main, required) {
			t.Fatalf("%s/main.tf does not bind the kms area form %q", area, required)
		}
	}

	variables := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "variables.tf")))
	for _, required := range []string{
		`variable "state_bucket_name"`,
		`variable "state_encryption_key"`,
		`variable "kms_key_rings"`,
		`variable "kms_crypto_keys"`,
		`variable "kms_crypto_key_iam_members"`,
		`^projects/[^/]+/locations/[^/]+/keyRings/[^/]+/cryptoKeys/[^/]+$`,
		`length(var.kms_key_rings) > 0`,
		`length(var.kms_crypto_keys) > 0`,
		`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`,
		`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`,
		`key_identity == format("%s/%s", var.kms_crypto_keys[key_identity].key_ring, var.kms_crypto_keys[key_identity].name)`,
		`contains(keys(var.kms_key_rings), key.key_ring)`,
		`contains(keys(var.kms_crypto_keys), member.crypto_key)`,
		`^(ENCRYPT_DECRYPT|ASYMMETRIC_SIGN|ASYMMETRIC_DECRYPT|HMAC)$`,
		`^(GOOGLE_SYMMETRIC_ENCRYPTION|EC_SIGN_P256_SHA256|EC_SIGN_P384_SHA384)$`,
		`^(SOFTWARE|HSM)$`,
		`tonumber(regex("^[0-9]+", key.rotation_period)) > 86400`,
		`^[0-9]+s$`,
		`^(roles|organizations/[0-9]+/roles|projects/[a-z][a-z0-9-]{4,28}[a-z0-9]/roles)/[a-zA-Z0-9._-]+$`,
		`^(user|serviceAccount|group|domain):[^ ]+$`,
	} {
		if !strings.Contains(variables, required) {
			t.Fatalf("%s/variables.tf does not bind the fail-closed validation form %q", area, required)
		}
	}
	// The organization instance supplies every concrete value; the core
	// never presets one.
	if strings.Contains(variables, "default") {
		t.Fatalf("%s/variables.tf carries a preset value; the organization instance supplies every concrete value", area)
	}

	readme := readRepositoryFile(t, filepath.Join(area, "README.md"))
	for _, required := range []string{"## Boundary", "## Import semantics", "## State backend", "## Verification", "key ring", "crypto key", "Never contains key material", "PREVENT"} {
		if !strings.Contains(readme, required) {
			t.Fatalf("%s/README.md does not document %q", area, required)
		}
	}
}

// TestLoggingAreaBindsTheBackendAndAuditExportForm binds the logging area to
// its governed change form: the gcs backend block referencing the
// instance-bound foundation state-home bucket with the state-key grammar
// prefix and no backend-side encryption options, the client-side
// engine-layer encryption block of the dual fortress standard, the
// engine-managed anchor-set audit export surface spanning the organization
// node (the child inclusion stays disabled, so the anchor never duplicates
// the zone audit exports of the trust-zone stacks), the folder grouping
// layers (one anchor per folder, the child inclusion stays disabled) and
// the hierarchy administration project (the unique writer identity pinned
// for the cross-project archive routing) — every anchor with the
// fail-closed prevent deletion policy (an anchor's destruction stops its
// level's audit trail silently while the live evidence boundary survives),
// the writer-grant semantics documentation (the provider's computed writer
// identity follows the anchor's birth — never a deterministic pre-birth
// assumption), and the fail-closed instance-binding validations in
// variables.tf.
func TestLoggingAreaBindsTheBackendAndAuditExportForm(t *testing.T) {
	area := "logging"

	versions := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "versions.tf")))
	for _, required := range []string{
		`key_provider "gcp_kms" "main"`,
		`kms_encryption_key = var.state_encryption_key`,
		`key_length = 32`,
		`encrypted_metadata_alias = "state-encryption"`,
		`method "aes_gcm" "main"`,
		`keys = key_provider.gcp_kms.main`,
		`state { method = method.aes_gcm.main enforced = true`,
		`plan { method = method.aes_gcm.main enforced = true`,
		`remote_state_data_sources { default { method = method.aes_gcm.main`,
	} {
		if !strings.Contains(versions, required) {
			t.Fatalf("%s/versions.tf does not bind the dual fortress engine-layer form %q", area, required)
		}
	}
	// The consumption form: exactly one backend block, of type gcs,
	// referencing the instance-bound foundation state-home bucket with the
	// state-key grammar prefix identifying exactly this root — and never a
	// backend-side encryption option, because the client-side engine layer
	// is the control.
	rawVersions := readRepositoryFile(t, filepath.Join(area, "versions.tf"))
	code := hclCodeMask(rawVersions)
	backendSites := keywordSites(rawVersions, code, "backend")
	if len(backendSites) != 1 {
		t.Fatalf("%s/versions.tf must carry exactly one backend block, found %d", area, len(backendSites))
	}
	label, after := hclLabel(rawVersions, backendSites[0]+len("backend"))
	if label != "gcs" {
		t.Fatalf("%s/versions.tf carries the backend type %q, want gcs", area, label)
	}
	body := blockBody(rawVersions, code, after)
	backendBody := rawVersions[body[0]:body[1]]
	for _, required := range []string{
		`bucket = var.state_bucket_name`,
		`prefix = "logging"`,
	} {
		if !strings.Contains(backendBody, required) {
			t.Fatalf("%s/versions.tf backend block does not bind %q", area, required)
		}
	}
	for _, forbidden := range []string{"encryption_key", "kms_encryption_key"} {
		if strings.Contains(backendBody, forbidden) {
			t.Fatalf("%s/versions.tf backend block carries the backend encryption option %q; the client-side engine layer is the control", area, forbidden)
		}
	}

	main := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "main.tf")))
	for _, required := range []string{
		`resource "google_logging_organization_sink" "organization_audit_export_anchors"`,
		`for_each = var.organization_audit_export_anchors`,
		`name = each.key`,
		`org_id = var.organization_id`,
		`destination = each.value.destination`,
		`filter = each.value.filter`,
		`description = each.value.description`,
		`include_children = false`,
		`deletion_policy = "PREVENT"`,
		`dynamic "exclusions"`,
		`resource "google_logging_folder_sink" "folder_audit_export_anchors"`,
		`for_each = var.folder_audit_export_anchors`,
		`folder = each.value.folder_id`,
		`resource "google_logging_project_sink" "project_audit_export_anchor"`,
		`project = var.project_audit_export_anchor.project_id`,
		`unique_writer_identity = true`,
	} {
		if !strings.Contains(main, required) {
			t.Fatalf("%s/main.tf does not bind the logging area form %q", area, required)
		}
	}

	variables := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "variables.tf")))
	for _, required := range []string{
		`variable "organization_id"`,
		`variable "state_bucket_name"`,
		`variable "state_encryption_key"`,
		`variable "organization_audit_export_anchors"`,
		`variable "folder_audit_export_anchors"`,
		`variable "project_audit_export_anchor"`,
		`can(regex("^[0-9]+$", var.organization_id))`,
		`can(regex("^[0-9]+$", folder_anchor.folder_id))`,
		`can(regex("^[a-z][a-z0-9-]{4,28}[a-z0-9]$", var.project_audit_export_anchor.project_id))`,
		`^projects/[^/]+/locations/[^/]+/keyRings/[^/]+/cryptoKeys/[^/]+$`,
		`length(var.organization_audit_export_anchors) > 0`,
		`^[A-Za-z0-9]([A-Za-z0-9._-]{0,98}[A-Za-z0-9])$`,
		`^storage\\.googleapis\\.com/[a-z0-9][a-z0-9._-]{1,61}[a-z0-9]$`,
		`length(anchor.filter) > 0`,
		`length(anchor.description) > 0 && length(anchor.description) <= 8000`,
	} {
		if !strings.Contains(variables, required) {
			t.Fatalf("%s/variables.tf does not bind the fail-closed validation form %q", area, required)
		}
	}
	// The organization instance supplies every concrete value; the core
	// never presets one.
	if strings.Contains(variables, "default") {
		t.Fatalf("%s/variables.tf carries a preset value; the organization instance supplies every concrete value", area)
	}

	readme := readRepositoryFile(t, filepath.Join(area, "README.md"))
	for _, required := range []string{"## Boundary", "## Writer grant semantics", "## Import semantics", "## State backend", "## Verification", "organization level", "computed writer identity", "PREVENT", "organizations/{{organization_id}}/sinks/{{sink_id}}", "folders/{{folder_id}}/sinks/{{name}}", "projects/{{project_id}}/sinks/{{name}}"} {
		if !strings.Contains(readme, required) {
			t.Fatalf("%s/README.md does not document %q", area, required)
		}
	}
}

// TestPolicyAreaBindsTheBackendAndOrgPolicyForm binds the policy area to its
// governed change form: the gcs backend block referencing the
// instance-bound foundation state-home bucket with the state-key grammar
// prefix and no backend-side encryption options, the client-side
// engine-layer encryption block of the dual fortress standard, the declared
// quota-carrier execution contract (the provider override posture bound to
// the instance-bound carrier and the organization-policy API enablement as
// the declared precondition of every policy surface, pinned to PREVENT),
// and the organization-level policy surface of the destruction discipline
// (the minimum scheduled-destruction duration value-set constraint carrying
// the in: prefixed duration form and the disable-before-destroy boolean
// constraint) — every policy pinning the provider-native deletion policy to
// PREVENT (a policy's destruction stops its discipline silently while the
// organization survives), and the fail-closed instance-binding validations
// in variables.tf.
func TestPolicyAreaBindsTheBackendAndOrgPolicyForm(t *testing.T) {
	area := "policy"

	versions := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "versions.tf")))
	for _, required := range []string{
		`key_provider "gcp_kms" "main"`,
		`kms_encryption_key = var.state_encryption_key`,
		`key_length = 32`,
		`encrypted_metadata_alias = "state-encryption"`,
		`method "aes_gcm" "main"`,
		`keys = key_provider.gcp_kms.main`,
		`state { method = method.aes_gcm.main enforced = true`,
		`plan { method = method.aes_gcm.main enforced = true`,
		`remote_state_data_sources { default { method = method.aes_gcm.main`,
	} {
		if !strings.Contains(versions, required) {
			t.Fatalf("%s/versions.tf does not bind the dual fortress engine-layer form %q", area, required)
		}
	}
	// The consumption form: exactly one backend block, of type gcs,
	// referencing the instance-bound foundation state-home bucket with the
	// state-key grammar prefix identifying exactly this root — and never a
	// backend-side encryption option, because the client-side engine layer
	// is the control.
	rawVersions := readRepositoryFile(t, filepath.Join(area, "versions.tf"))
	code := hclCodeMask(rawVersions)
	backendSites := keywordSites(rawVersions, code, "backend")
	if len(backendSites) != 1 {
		t.Fatalf("%s/versions.tf must carry exactly one backend block, found %d", area, len(backendSites))
	}
	label, after := hclLabel(rawVersions, backendSites[0]+len("backend"))
	if label != "gcs" {
		t.Fatalf("%s/versions.tf carries the backend type %q, want gcs", area, label)
	}
	body := blockBody(rawVersions, code, after)
	backendBody := rawVersions[body[0]:body[1]]
	for _, required := range []string{
		`bucket = var.state_bucket_name`,
		`prefix = "policy"`,
	} {
		if !strings.Contains(backendBody, required) {
			t.Fatalf("%s/versions.tf backend block does not bind %q", area, required)
		}
	}
	for _, forbidden := range []string{"encryption_key", "kms_encryption_key"} {
		if strings.Contains(backendBody, forbidden) {
			t.Fatalf("%s/versions.tf backend block carries the backend encryption option %q; the client-side engine layer is the control", area, forbidden)
		}
	}

	main := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "main.tf")))
	for _, required := range []string{
		`provider "google"`,
		`user_project_override = true`,
		`billing_project = var.quota_project`,
		`resource "google_project_service" "orgpolicy_api"`,
		`project = var.quota_project`,
		`service = "orgpolicy.googleapis.com"`,
		`disable_on_destroy = false`,
		`disable_dependent_services = false`,
		`resource "google_org_policy_policy" "minimum_destroy_scheduled_duration"`,
		`name = "organizations/${var.organization_id}/policies/cloudkms.minimumDestroyScheduledDuration"`,
		`parent = "organizations/${var.organization_id}"`,
		`allowed_values = ["in:${var.minimum_destroy_scheduled_duration}"]`,
		`resource "google_org_policy_policy" "disable_before_destroy"`,
		`name = "organizations/${var.organization_id}/policies/cloudkms.disableBeforeDestroy"`,
		`enforce = var.disable_before_destroy ? "TRUE" : "FALSE"`,
	} {
		if !strings.Contains(main, required) {
			t.Fatalf("%s/main.tf does not bind the policy area form %q", area, required)
		}
	}
	// All three enforcement surfaces pin the provider-native deletion policy
	// to the prevent form: a policy's destruction stops its discipline
	// silently, and disabling the API stops the enforcement channel of every
	// organization policy silently.
	if strings.Count(main, `deletion_policy = "PREVENT"`) != 3 {
		t.Fatalf("%s/main.tf must pin the deletion policy to PREVENT on both organization policies and on the API enablement surface", area)
	}
	// Every policy surface orders its birth behind the declared enablement
	// precondition — exactly two depends_on bindings, one per policy.
	if strings.Count(main, `depends_on = [google_project_service.orgpolicy_api]`) != 2 {
		t.Fatalf("%s/main.tf must order both organization policies behind the declared API enablement precondition", area)
	}

	variables := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "variables.tf")))
	for _, required := range []string{
		`variable "state_bucket_name"`,
		`variable "state_encryption_key"`,
		`variable "organization_id"`,
		`variable "minimum_destroy_scheduled_duration"`,
		`variable "disable_before_destroy"`,
		`variable "quota_project"`,
		`^projects/[^/]+/locations/[^/]+/keyRings/[^/]+/cryptoKeys/[^/]+$`,
		`^[0-9]+$`,
		`^(7d|15d|30d|60d|90d|120d)$`,
		`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`,
	} {
		if !strings.Contains(variables, required) {
			t.Fatalf("%s/variables.tf does not bind the fail-closed validation form %q", area, required)
		}
	}
	// The organization instance supplies every concrete value; the core
	// never presets one.
	if strings.Contains(variables, "default") {
		t.Fatalf("%s/variables.tf carries a preset value; the organization instance supplies every concrete value", area)
	}

	readme := readRepositoryFile(t, filepath.Join(area, "README.md"))
	for _, required := range []string{"## Boundary", "## Quota attribution", "quota project", "## Import semantics", "## State backend", "## Verification", "destruction discipline", "PREVENT", "{{parent}}/policies/{{name}}"} {
		if !strings.Contains(readme, required) {
			t.Fatalf("%s/README.md does not document %q", area, required)
		}
	}
}

func TestCustomPropertiesProjectionAreaIsValueFree(t *testing.T) {
	area := filepath.Join("hosting-platforms", "github", "custom-properties")

	main := readRepositoryFile(t, filepath.Join(area, "main.tf"))
	// The execution contract of the root is part of the declaration (the
	// DPI-33 precedent): the provider block binds the instance-bound
	// organization through the pinned provider's forward-compatible owner
	// argument — the organization argument is documented deprecated and
	// removed in a future major release.
	for _, required := range []string{
		"github_organization_custom_properties",
		"github_repository_custom_property",
		"for_each = var.definitions",
		"values_editable_by",
		"depends_on",
		`provider "github"`,
		`owner = var.organization`,
	} {
		if !strings.Contains(main, required) {
			t.Fatalf("%s/main.tf does not contain %q", area, required)
		}
	}
	for _, forbidden := range []string{"quality-gates", "linux-only", `"full"`, "pending"} {
		if strings.Contains(main, forbidden) {
			t.Fatalf("%s/main.tf carries the concrete governance value %q; the projection module is value-free", area, forbidden)
		}
	}

	variables := readRepositoryFile(t, filepath.Join(area, "variables.tf"))
	for _, required := range []string{`variable "definitions"`, `variable "assignments"`, `variable "organization"`, `^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`} {
		if !strings.Contains(variables, required) {
			t.Fatalf("%s/variables.tf does not declare %q", area, required)
		}
	}

	// The consumption form (the DPI-13 precedent for a root born without a
	// backend): exactly one gcs backend block with the state-key grammar
	// prefix identifying exactly this root, the client-side engine layer of
	// the dual fortress standard, and the instance-bound state variables with
	// their fail-closed validations. The area stays value-free throughout.
	versions := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "versions.tf")))
	for _, required := range []string{
		`backend "gcs" { bucket = var.state_bucket_name prefix = "custom-properties" }`,
		`key_provider "gcp_kms" "main"`,
		`kms_encryption_key = var.state_encryption_key`,
		`key_length = 32`,
		`encrypted_metadata_alias = "state-encryption"`,
		`method "aes_gcm" "main"`,
		`keys = key_provider.gcp_kms.main`,
		`state { method = method.aes_gcm.main enforced = true`,
		`plan { method = method.aes_gcm.main enforced = true`,
		`remote_state_data_sources { default { method = method.aes_gcm.main`,
	} {
		if !strings.Contains(versions, required) {
			t.Fatalf("%s/versions.tf does not bind the state consumption form %q", area, required)
		}
	}
	rawVersions := readRepositoryFile(t, filepath.Join(area, "versions.tf"))
	code := hclCodeMask(rawVersions)
	if backendSites := keywordSites(rawVersions, code, "backend"); len(backendSites) != 1 {
		t.Fatalf("%s/versions.tf must carry exactly one backend block, found %d", area, len(backendSites))
	}
	for _, required := range []string{`variable "state_bucket_name"`, `variable "state_encryption_key"`} {
		if !strings.Contains(variables, required) {
			t.Fatalf("%s/variables.tf does not declare %q", area, required)
		}
	}

	readme := readRepositoryFile(t, filepath.Join(area, "README.md"))
	for _, required := range []string{"## Boundary", "values_editable_by", "org_actors", "## State backend", "## Execution contract"} {
		if !strings.Contains(readme, required) {
			t.Fatalf("%s/README.md does not document %q", area, required)
		}
	}
}

// TestGatewayIdentityAreaBindsTheCredentialBindingForm binds the
// gateway-identity area to the engine-managed credential-binding form of the
// hosting-native CI credentials convention: the state backend consumption and
// the client-side engine-layer encryption block of the dual fortress standard
// (this root's state carries every federation condition and IAM binding of the
// lanes, so the engine layer is the control), the estate pool with the
// provider-native deletion policy pinned to PREVENT, one GitHub OIDC provider
// per lane with the repository-organization-and-environment subject-claim
// condition against the platform token authority, the lane service account
// with its pool-derived repository principal-set federation binding, the
// tenant-scoped secret container with its resource-sharp single-secret
// accessor binding and the complete-or-absent customer-managed encryption form
// including the platform service-agent key authorization, and the
// hosting-platform side of the same contract (the protected environment plus
// the three lane variables derived from the declared cloud resources, never
// restated as literals). The guard additionally binds the forbidden forms of
// the credential law fail-closed: no exported service-account key surface, no
// wildcard or project-wide secret surface, no credential value in the
// declaration, and no preset organization, project or lane value. The area
// additionally binds the channel machine identity of the infrastructure-apply
// class: the channel coordinate is declared as a validated variable, every
// lane repository is bound to that single installation, and the README
// documents the channel form with its bootstrap execution window and import
// contract.
func TestGatewayIdentityAreaBindsTheCredentialBindingForm(t *testing.T) {
	area := "gateway-identity"

	versions := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "versions.tf")))
	for _, required := range []string{
		`key_provider "gcp_kms" "main"`,
		`kms_encryption_key = var.state_encryption_key`,
		`key_length = 32`,
		`encrypted_metadata_alias = "state-encryption"`,
		`method "aes_gcm" "main"`,
		`keys = key_provider.gcp_kms.main`,
		`state { method = method.aes_gcm.main enforced = true`,
		`plan { method = method.aes_gcm.main enforced = true`,
		`remote_state_data_sources { default { method = method.aes_gcm.main`,
	} {
		if !strings.Contains(versions, required) {
			t.Fatalf("%s/versions.tf does not bind the dual fortress engine-layer form %q", area, required)
		}
	}
	// The consumption form: exactly one backend block, of type gcs, referencing
	// the instance-bound foundation state-home bucket with the state-key
	// grammar prefix identifying exactly this root — and never a backend-side
	// encryption option, because the client-side engine layer is the control.
	rawVersions := readRepositoryFile(t, filepath.Join(area, "versions.tf"))
	code := hclCodeMask(rawVersions)
	backendSites := keywordSites(rawVersions, code, "backend")
	if len(backendSites) != 1 {
		t.Fatalf("%s/versions.tf must carry exactly one backend block, found %d", area, len(backendSites))
	}
	label, after := hclLabel(rawVersions, backendSites[0]+len("backend"))
	if label != "gcs" {
		t.Fatalf("%s/versions.tf carries the backend type %q, want gcs", area, label)
	}
	body := blockBody(rawVersions, code, after)
	backendBody := rawVersions[body[0]:body[1]]
	for _, required := range []string{
		`bucket = var.state_bucket_name`,
		`prefix = "gateway-identity"`,
	} {
		if !strings.Contains(backendBody, required) {
			t.Fatalf("%s/versions.tf backend block does not bind %q", area, required)
		}
	}
	for _, forbidden := range []string{"encryption_key", "kms_encryption_key"} {
		if strings.Contains(backendBody, forbidden) {
			t.Fatalf("%s/versions.tf backend block carries the backend encryption option %q; the client-side engine layer is the control", area, forbidden)
		}
	}

	main := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "main.tf")))
	for _, required := range []string{
		`provider "google"`,
		`project = var.gateway_project`,
		`provider "github"`,
		`owner = var.organization`,
		`resource "google_iam_workload_identity_pool" "gateway"`,
		`workload_identity_pool_id = var.pool_id`,
		`resource "google_iam_workload_identity_pool_provider" "gateway"`,
		`for_each = var.lanes`,
		`attribute_condition = "assertion.repository_owner == \"${var.organization}\" && assertion.repository == \"${each.value.repository}\" && assertion.environment == \"${each.value.environment}\""`,
		`issuer_uri = "https://token.actions.githubusercontent.com"`,
		`"attribute.repository" = "assertion.repository"`,
		`"attribute.environment" = "assertion.environment"`,
		`resource "google_service_account" "gateway_lane"`,
		`account_id = each.value.service_account_id`,
		`resource "google_service_account_iam_member" "gateway_federation"`,
		`role = each.value.federation_role`,
		`member = "principalSet://iam.googleapis.com/${google_iam_workload_identity_pool.gateway.name}/attribute.repository/${each.value.repository}"`,
		`resource "google_secret_manager_secret" "gateway_lane"`,
		`secret_id = each.value.secret_id`,
		`labels = each.value.secret_labels`,
		`resource "google_kms_crypto_key_iam_member" "gateway_secret_cmek"`,
		`if lane.secret_cmek_key_name != null`,
		`resource "google_secret_manager_secret_iam_member" "gateway_lane_access"`,
		`role = each.value.accessor_role`,
		`member = google_service_account.gateway_lane[each.key].member`,
		`resource "github_repository_environment" "gateway_lane"`,
		`resource "github_actions_environment_variable" "gateway_wif_provider"`,
		`value = google_iam_workload_identity_pool_provider.gateway[each.key].name`,
		`resource "github_actions_environment_variable" "gateway_service_account"`,
		`value = google_service_account.gateway_lane[each.key].email`,
		`resource "github_actions_environment_variable" "gateway_project_id"`,
		`value = var.gateway_project`,
		`resource "github_app_installation_repository" "gateway_lane_channel"`,
		`installation_id = var.channel.installation_id`,
		`repository = split("/", each.value.repository)[1]`,
	} {
		if !strings.Contains(main, required) {
			t.Fatalf("%s/main.tf does not bind the credential-binding form %q", area, required)
		}
	}
	// Every permanent identity, pool, provider and secret container pins the
	// provider-native deletion policy to PREVENT: the destruction of a
	// credential-binding surface silently orphans the lane bindings while the
	// live objects survive, so a retirement runs through the explicit abandon
	// path. The count is bound exactly: the pool, one form per lane class
	// surface (provider, service account, secret) — three lane-scoped surfaces
	// plus the pool.
	if got := strings.Count(main, `deletion_policy = "PREVENT"`); got != 4 {
		t.Fatalf("%s/main.tf pins the deletion policy %d times, want the pool plus the three per-lane identity and secret surfaces", area, got)
	}
	// The credential law's forbidden forms stay structurally absent.
	for _, forbidden := range []string{
		"google_service_account_key",
		"service_account_key",
		`secret_id = "AI_GATEWAY_`,
		`account_id = "`,
		`provider_id = "github-`,
		"allUsers",
		"allAuthenticatedUsers",
	} {
		if strings.Contains(main, forbidden) {
			t.Fatalf("%s/main.tf carries the forbidden form %q; no exported key, no wildcard principal and no concrete identity value ever enters the credential-binding declaration", area, forbidden)
		}
	}

	variables := normalizeWhitespace(readRepositoryFile(t, filepath.Join(area, "variables.tf")))
	for _, required := range []string{
		`variable "state_bucket_name"`,
		`variable "state_encryption_key"`,
		`variable "organization"`,
		`variable "gateway_project"`,
		`variable "pool_id"`,
		`variable "lanes"`,
		`^projects/[^/]+/locations/[^/]+/keyRings/[^/]+/cryptoKeys/[^/]+$`,
		`^[a-z0-9-]{4,32}$`,
		`!startswith(var.pool_id, "gcp-")`,
		`^[a-z]([-a-z0-9]*[a-z0-9])$`,
		`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`,
		`startswith(lane.repository, "${var.organization}/")`,
		`can(regex(":", lane.environment))`,
		`^(roles|organizations/[0-9]+/roles|projects/[a-z][a-z0-9-]{4,28}[a-z0-9]/roles)/[a-zA-Z0-9._-]+$`,
		`^serviceAccount:service-[0-9]+@gcp-sa-secretmanager\\.iam\\.gserviceaccount\\.com$`,
		`length(distinct([for lane in var.lanes : lane.service_account_id])) == length(var.lanes)`,
		`length(distinct([for lane in var.lanes : lane.secret_id])) == length(var.lanes)`,
		`variable "channel"`,
		`can(regex("^[a-z0-9]([a-z0-9-]*[a-z0-9])?$", var.channel.app_slug))`,
		`can(regex("^[0-9]+$", var.channel.installation_id))`,
	} {
		if !strings.Contains(variables, required) {
			t.Fatalf("%s/variables.tf does not bind the fail-closed validation form %q", area, required)
		}
	}
	// The organization instance supplies every concrete value; the core never
	// presets one.
	if strings.Contains(variables, "default") {
		t.Fatalf("%s/variables.tf carries a preset value; the organization instance supplies every concrete value", area)
	}

	readme := readRepositoryFile(t, filepath.Join(area, "README.md"))
	for _, required := range []string{
		"## Boundary",
		"## Coverage contract",
		"## Execution contract",
		"## Credential boundary",
		"## Import semantics",
		"## State backend",
		"## Verification",
		"never part of this declaration",
		"no-exported-key",
		"channel.tofutest.hcl",
		"infrastructure-apply class",
		"{{installation_id}}:{{repository}}",
	} {
		if !strings.Contains(readme, required) {
			t.Fatalf("%s/README.md does not document %q", area, required)
		}
	}
}

func TestRulesetsProjectionAreaIsValueFree(t *testing.T) {
	area := filepath.Join("hosting-platforms", "github", "rulesets")

	main := readRepositoryFile(t, filepath.Join(area, "main.tf"))
	for _, required := range []string{
		"github_organization_ruleset",
		"for_each = var.rulesets",
		`required_approving_review_count   = var.review_posture == "solo" ? 0 : pull_request.value.required_approving_review_count`,
		`require_code_owner_review         = var.review_posture == "solo" ? false : pull_request.value.require_code_owner_review`,
		`require_last_push_approval        = var.review_posture == "solo" ? false : pull_request.value.require_last_push_approval`,
		"bypass_actors",
		"conditions",
		"ref_name",
	} {
		if !strings.Contains(main, required) {
			t.Fatalf("%s/main.tf does not contain %q", area, required)
		}
	}
	for _, forbidden := range []string{"quality-gates", "linux-only", `"full"`, "pending", "refs/tags/", "refs/heads/"} {
		if strings.Contains(main, forbidden) {
			t.Fatalf("%s/main.tf carries the concrete governance value %q; the projection module is value-free", area, forbidden)
		}
	}

	variables := readRepositoryFile(t, filepath.Join(area, "variables.tf"))
	for _, required := range []string{`variable "rulesets"`, `variable "review_posture"`, `var.review_posture == "solo" || var.review_posture == "multi"`} {
		if !strings.Contains(variables, required) {
			t.Fatalf("%s/variables.tf does not declare %q", area, required)
		}
	}

	readme := readRepositoryFile(t, filepath.Join(area, "README.md"))
	for _, required := range []string{"## Boundary", "bypass", "evaluate", "review_posture"} {
		if !strings.Contains(readme, required) {
			t.Fatalf("%s/README.md does not document %q", area, required)
		}
	}
}

// repositorySettingsIgnoredAttributes is the curated non-governance
// contract of the repository-settings projection: every optional
// non-computed attribute of the pinned integrations/github repository
// resource that the fleet does not govern. The two fleet-governed settings
// flags are the only configured optional attributes; a provider upgrade
// that adds or renames an optional attribute fails the exact-set proof
// until the set is re-curated in a reviewed change.
var repositorySettingsIgnoredAttributes = []string{
	"allow_auto_merge",
	"allow_merge_commit",
	"allow_squash_merge",
	"allow_update_branch",
	"archive_on_destroy",
	"archived",
	"auto_init",
	"description",
	"gitignore_template",
	"has_discussions",
	"has_downloads",
	"has_issues",
	"has_projects",
	"has_wiki",
	"homepage_url",
	"is_template",
	"license_template",
	"merge_commit_message",
	"merge_commit_title",
	"squash_merge_commit_message",
	"squash_merge_commit_title",
}

func TestRepositorySettingsProjectionAreaIsValueFree(t *testing.T) {
	area := filepath.Join("hosting-platforms", "github", "repository-settings")

	main := readRepositoryFile(t, filepath.Join(area, "main.tf"))
	for _, required := range []string{
		"github_repository",
		"for_each = var.repository_settings",
		"each.value.allow_rebase_merge",
		"each.value.delete_branch_on_merge",
		"lifecycle",
		"ignore_changes",
	} {
		if !strings.Contains(main, required) {
			t.Fatalf("%s/main.tf does not contain %q", area, required)
		}
	}
	for _, forbidden := range []string{"quality-gates", "linux-only", `"full"`, "pending", "import {"} {
		if strings.Contains(main, forbidden) {
			t.Fatalf("%s/main.tf carries %q; the projection module is value-free and adoption-free", area, forbidden)
		}
	}

	// The ignore set is proven as an exact set: the two governed settings
	// flags are the only configured optional attributes, and the curated set
	// names every other optional non-computed attribute of the pinned
	// provider surface.
	start := strings.Index(main, "ignore_changes = [")
	if start < 0 {
		t.Fatalf("%s/main.tf does not carry an ignore_changes list", area)
	}
	block := main[start+len("ignore_changes = ["):]
	end := strings.Index(block, "]")
	if end < 0 {
		t.Fatalf("%s/main.tf ignore_changes list is not closed", area)
	}
	got := []string{}
	for _, line := range strings.Split(block[:end], "\n") {
		trimmed := strings.TrimSuffix(strings.TrimSpace(line), ",")
		if trimmed != "" {
			got = append(got, trimmed)
		}
	}
	slices.Sort(got)
	want := slices.Clone(repositorySettingsIgnoredAttributes)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("%s/main.tf ignore_changes set %v does not match the curated contract %v", area, got, want)
	}

	variables := readRepositoryFile(t, filepath.Join(area, "variables.tf"))
	for _, required := range []string{`variable "repository_settings"`} {
		if !strings.Contains(variables, required) {
			t.Fatalf("%s/variables.tf does not declare %q", area, required)
		}
	}

	readme := readRepositoryFile(t, filepath.Join(area, "README.md"))
	for _, required := range []string{"## Boundary", "## Coverage contract", "## Adoption contract", "## Ready state", "contents:write"} {
		if !strings.Contains(readme, required) {
			t.Fatalf("%s/README.md does not document %q", area, required)
		}
	}
}

func TestModuleIdentityAndQualityContract(t *testing.T) {
	goMod := readRepositoryFile(t, "go.mod")
	for _, required := range []string{
		"module github.com/t33n-software/developer-platform-infrastructure",
		"go 1.26",
		"toolchain go1.27.3",
	} {
		if !strings.Contains(goMod, required) {
			t.Fatalf("go.mod does not contain %q", required)
		}
	}

	quality := readRepositoryFile(t, "git-governance.quality.json")
	for _, required := range []string{
		`"schemaVersion": 4`,
		`"language": "go"`,
		`"version": "1.27.3"`,
		`"extends": ["opentofu@1"]`,
		"developer-platform-infrastructure-source-quality",
	} {
		if !strings.Contains(quality, required) {
			t.Fatalf("git-governance.quality.json does not contain %q", required)
		}
	}

	var qualityConfig struct {
		Gates []struct {
			Name    string   `json:"name"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"gates"`
	}
	if err := json.Unmarshal([]byte(quality), &qualityConfig); err != nil {
		t.Fatalf("git-governance.quality.json is not valid JSON: %v", err)
	}
	if len(qualityConfig.Gates) != 1 {
		t.Fatalf("git-governance.quality.json carries %d gates, want exactly the canonical gate chain", len(qualityConfig.Gates))
	}
	if qualityConfig.Gates[0].Name != "developer-platform-infrastructure-source-quality" ||
		qualityConfig.Gates[0].Command != "go" ||
		!slices.Equal(qualityConfig.Gates[0].Args, []string{"tool", "-modfile", "tools/go.mod", "quality-gate"}) {
		t.Fatal("the gate does not invoke the canonical gate chain through the tooling module pin")
	}
	for _, forbidden := range []string{`"./cmd/build"`, `"./cmd/check-coverage"`, `"defaults"`, `"project"`} {
		if strings.Contains(quality, forbidden) {
			t.Fatalf("git-governance.quality.json still contains %s", forbidden)
		}
	}
	for _, chainCopy := range []string{"cmd/build", "cmd/check-coverage"} {
		if _, err := os.Stat(repositoryPath(filepath.FromSlash(chainCopy))); !os.IsNotExist(err) {
			t.Fatalf("the repo-local gate chain copy %s must not exist", chainCopy)
		}
	}

	lefthook := readRepositoryFile(t, "lefthook.yml")
	if !strings.Contains(lefthook, "git-governance --interactive never validate pre-push --remote") {
		t.Fatal("lefthook.yml does not bind the canonical pre-push validation")
	}
}

func TestGoToolchainAndBuildToolingContract(t *testing.T) {
	toolsMod := readRepositoryFile(t, filepath.Join("tools", "go.mod"))
	for _, required := range []string{
		"module github.com/t33n-software/developer-platform-infrastructure/tools",
		"toolchain go1.27.3",
		"github.com/evilmartians/lefthook/v2",
		"golang.org/x/vuln/cmd/govulncheck",
		"honnef.co/go/tools/cmd/staticcheck",
		"github.com/t33n-software/go-quality-authority/cmd/quality-gate",
		"github.com/t33n-software/go-quality-authority/cmd/check-coverage",
		"github.com/t33n-software/repository-governance/v2/cmd/verify-canonical",
		"github.com/t33n-software/supply-chain-governance",
	} {
		if !strings.Contains(toolsMod, required) {
			t.Fatalf("tools/go.mod does not contain %q", required)
		}
	}
	if _, err := os.Stat(repositoryPath("tools", "go.sum")); err != nil {
		t.Fatalf("tools/go.sum is missing: %v", err)
	}

	manifest := readBindingManifest(t)
	for _, caller := range []string{"ci.yml", "codeql.yml"} {
		content := readRepositoryFile(t, ".github/workflows/"+caller)
		if !strings.Contains(content, "uses: "+manifest.Home.Repository+"/.github/workflows/reusable-") {
			t.Fatalf("the caller %s does not reference a home payload", caller)
		}
	}

	lefthook := readRepositoryFile(t, "lefthook.yml")
	for _, required := range []string{
		"commit-msg:",
		`git-governance --interactive never commit validate --message-file "{1}"`,
		"pre-push:",
		`git-governance --interactive never validate pre-push --remote "{1}"`,
	} {
		if !strings.Contains(lefthook, required) {
			t.Fatalf("lefthook.yml does not contain %q", required)
		}
	}

	traceability := readRepositoryFile(t, filepath.Join("docs", "TRACEABILITY.md"))
	if !strings.Contains(traceability, "DPI-7") {
		t.Fatal("TRACEABILITY.md does not contain DPI-7")
	}
}

// TestCustomConditionsBindContainsToCollectionArguments is the static
// evaluation-safety guard of the proven defect class: a contains call whose
// first argument is a string errors only when a value is evaluated and passes
// format, initialization and validation silently. The guard binds the class
// fail-closed: every contains call in every HCL surface of the core must
// resolve its first argument to a collection type (list, set or tuple) — a
// string, a map, an unresolvable reference or an unknown form is a violation.
func TestCustomConditionsBindContainsToCollectionArguments(t *testing.T) {
	for _, path := range repositoryFiles(t, []string{".tf"}) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile(%q) error = %v", path, err)
		}
		content := string(raw)
		code := hclCodeMask(content)
		env := bindHCLEvaluationTypes(t, path, content, code)
		for _, site := range containsCallSites(content, code) {
			firstArgument := firstCallArgument(content, site)
			if err := proveCollectionFirstArgument(firstArgument, env); err != nil {
				t.Fatalf("%s: the contains call with first argument %q is not evaluation-safe: %v", path, firstArgument, err)
			}
		}
	}
}

// hclEvaluationEnv carries the deterministic type evidence of one HCL root:
// the declared variable types of the root directory and the for-binding
// element types of the single file under analysis.
type hclEvaluationEnv struct {
	variables map[string]*hclType
	forValues map[string]*hclType
}

// hclType is the minimal type model the evaluation-safety guard resolves
// against: leaves, collection constructors and object attribute maps.
type hclType struct {
	kind  string
	elem  *hclType
	attrs map[string]*hclType
}

func (t *hclType) isContainsCollection() bool {
	return t != nil && (t.kind == "list" || t.kind == "set" || t.kind == "tuple")
}

// hclCodeMask marks every byte of the content that is real HCL code; comments,
// string interiors and heredoc bodies are masked out so structural scans never
// match prose or literal text.
func hclCodeMask(content string) []bool {
	mask := make([]bool, len(content))
	for i := range mask {
		mask[i] = true
	}
	i := 0
	for i < len(content) {
		switch {
		case strings.HasPrefix(content[i:], "/*"):
			end := strings.Index(content[i+2:], "*/")
			if end < 0 {
				end = len(content) - i - 2
			}
			for j := i; j < i+2+end+2 && j < len(content); j++ {
				mask[j] = false
			}
			i += 2 + end + 2
		case strings.HasPrefix(content[i:], "//") || content[i] == '#':
			end := strings.IndexByte(content[i:], '\n')
			if end < 0 {
				end = len(content) - i
			}
			for j := i; j < i+end; j++ {
				mask[j] = false
			}
			i += end
		case strings.HasPrefix(content[i:], "<<"):
			heredocEnd := hclHeredocEnd(content, i)
			for j := i; j < heredocEnd; j++ {
				mask[j] = false
			}
			i = heredocEnd
		case content[i] == '"':
			end := i + 1
			for end < len(content) {
				if content[end] == '"' && content[end-1] != '\\' {
					break
				}
				end++
			}
			if end >= len(content) {
				end = len(content) - 1
			}
			for j := i + 1; j < end; j++ {
				mask[j] = false
			}
			i = end + 1
		default:
			i++
		}
	}
	return mask
}

// hclHeredocEnd returns the end offset of the heredoc starting at the given
// offset of the opening marker.
func hclHeredocEnd(content string, start int) int {
	lineEnd := strings.IndexByte(content[start:], '\n')
	if lineEnd < 0 {
		return len(content)
	}
	marker := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(content[start:start+lineEnd], "<<"), "-"))
	if marker == "" {
		return start + lineEnd
	}
	rest := content[start+lineEnd:]
	offset := 0
	for offset < len(rest) {
		next := strings.IndexByte(rest[offset:], '\n')
		if next < 0 {
			next = len(rest) - offset
		}
		line := strings.TrimSpace(rest[offset : offset+next])
		offset += next + 1
		if line == marker {
			return start + lineEnd + offset
		}
	}
	return len(content)
}

// bindHCLEvaluationTypes builds the type evidence of the root that owns the
// given file: the declared variable types from every file of the root
// directory plus the for-binding element types of the file itself.
func bindHCLEvaluationTypes(t *testing.T, path string, content string, code []bool) hclEvaluationEnv {
	t.Helper()
	env := hclEvaluationEnv{variables: map[string]*hclType{}, forValues: map[string]*hclType{}}
	root := filepath.Dir(path)
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("ReadDir(%q) error = %v", root, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".tf" {
			continue
		}
		sibling, err := os.ReadFile(filepath.Join(root, entry.Name()))
		if err != nil {
			t.Fatalf("ReadFile(%q) error = %v", entry.Name(), err)
		}
		for name, declared := range declaredVariableTypes(t, entry.Name(), string(sibling)) {
			env.variables[name] = declared
		}
	}
	for name, bound := range forBindingTypes(t, path, content, code, env) {
		env.forValues[name] = bound
	}
	return env
}

// declaredVariableTypes extracts the declared type of every variable block of
// one file; a variable without a decodable type is a guard failure, never a
// silent pass.
func declaredVariableTypes(t *testing.T, name string, content string) map[string]*hclType {
	t.Helper()
	code := hclCodeMask(content)
	declared := map[string]*hclType{}
	for _, site := range keywordSites(content, code, "variable") {
		label, after := hclLabel(content, site+len("variable"))
		if label == "" {
			t.Fatalf("%s: a variable block without a readable label is not evaluation-safe", name)
		}
		body := blockBody(content, code, after)
		typeExpression := typeExpressionOf(content, code, body)
		if typeExpression == "" {
			t.Fatalf("%s: the variable %q carries no decodable type declaration", name, label)
		}
		declared[label] = parseHCLType(typeExpression)
	}
	return declared
}

// forBindingTypes extracts the element types of every for-binding of one file
// in textual order so inner bindings resolve against outer ones.
func forBindingTypes(t *testing.T, path string, content string, code []bool, env hclEvaluationEnv) map[string]*hclType {
	t.Helper()
	bound := map[string]*hclType{}
	for _, site := range keywordSites(content, code, "for") {
		cursor := skipSpace(content, site+len("for"))
		specEnd := cursor
		for specEnd < len(content) && !strings.HasPrefix(content[specEnd:], " in ") {
			specEnd++
		}
		if specEnd >= len(content) {
			t.Fatalf("%s: a for-binding without an in clause is not evaluation-safe", path)
		}
		variableNames := strings.Split(strings.TrimSpace(content[cursor:specEnd]), ",")
		collectionStart := skipSpace(content, specEnd+len(" in "))
		collectionEnd := collectionStart
		depth := 0
		for collectionEnd < len(content) {
			r := content[collectionEnd]
			switch r {
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				depth--
			case ':':
				if depth == 0 {
					goto collectionDone
				}
			}
			collectionEnd++
		}
	collectionDone:
		if collectionEnd >= len(content) {
			t.Fatalf("%s: a for-binding without a body separator is not evaluation-safe", path)
		}
		collectionType := resolveHCLExpressionType(strings.TrimSpace(content[collectionStart:collectionEnd]), env, bound)
		var valueType *hclType
		switch {
		case collectionType == nil:
			valueType = nil
		case collectionType.kind == "map" || collectionType.kind == "object":
			valueType = collectionType.elem
		case collectionType.kind == "list" || collectionType.kind == "set" || collectionType.kind == "tuple":
			valueType = collectionType.elem
		default:
			valueType = nil
		}
		bindForValue := func(name, role string) {
			name = strings.TrimSpace(name)
			var roleType *hclType
			if role == "key" {
				roleType = &hclType{kind: "string"}
			} else {
				roleType = valueType
			}
			if existing, exists := bound[name]; exists {
				if !sameHCLType(existing, roleType) {
					t.Fatalf("%s: the for-binding %q is ambiguous within one file", path, name)
				}
				return
			}
			bound[name] = roleType
		}
		if len(variableNames) == 2 {
			bindForValue(variableNames[0], "key")
			bindForValue(variableNames[1], "value")
		} else {
			bindForValue(variableNames[0], "value")
		}
	}
	return bound
}

// sameHCLType reports whether two resolved types are identical in kind,
// element type and attribute set.
func sameHCLType(a, b *hclType) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.kind != b.kind {
		return false
	}
	if !sameHCLType(a.elem, b.elem) {
		return false
	}
	if a.attrs == nil || b.attrs == nil {
		return a.attrs == nil && b.attrs == nil
	}
	if len(a.attrs) != len(b.attrs) {
		return false
	}
	for name, attr := range a.attrs {
		other, ok := b.attrs[name]
		if !ok || !sameHCLType(attr, other) {
			return false
		}
	}
	return true
}

// containsCallSites returns the offsets of every contains call in code
// position; the identifier must stand alone.
func containsCallSites(content string, code []bool) []int {
	sites := []int{}
	for i := 0; i+len("contains") <= len(content); i++ {
		if !code[i] || !strings.HasPrefix(content[i:], "contains") {
			continue
		}
		if i > 0 && isHCLIdentifierRune(content[i-1]) {
			continue
		}
		after := skipSpace(content, i+len("contains"))
		if after < len(content) && content[after] == '(' {
			sites = append(sites, after)
		}
		i = after
	}
	return sites
}

// firstCallArgument extracts the first top-level argument of the call whose
// opening parenthesis sits at the given offset.
func firstCallArgument(content string, openParen int) string {
	depth := 0
	for i := openParen; i < len(content); i++ {
		switch content[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return strings.TrimSpace(content[openParen+1 : i])
			}
		case ',':
			if depth == 1 {
				return strings.TrimSpace(content[openParen+1 : i])
			}
		}
	}
	return ""
}

// proveCollectionFirstArgument proves that the first argument of a contains
// call resolves to a contains-compatible collection type; every other outcome
// is a violation of the evaluation-safety guard.
func proveCollectionFirstArgument(argument string, env hclEvaluationEnv) error {
	if argument == "" {
		return fmt.Errorf("the call carries no readable first argument")
	}
	if strings.HasPrefix(argument, "\"") {
		return fmt.Errorf("the first argument is a string literal; contains requires a list, tuple or set")
	}
	if name, _, ok := strings.Cut(argument, "("); ok && collectionReturningFunctions[strings.TrimSpace(name)] {
		return nil
	}
	resolved := resolveHCLExpressionType(argument, env, env.forValues)
	if resolved == nil {
		return fmt.Errorf("the first argument type is not resolvable; the guard is fail-closed")
	}
	if !resolved.isContainsCollection() {
		return fmt.Errorf("the first argument resolves to %q; contains requires a list, tuple or set", resolved.kind)
	}
	return nil
}

// collectionReturningFunctions is the closed set of built-in calls whose
// result is a contains-compatible collection.
var collectionReturningFunctions = map[string]bool{
	"compact": true, "concat": true, "distinct": true, "flatten": true,
	"keys": true, "range": true, "reverse": true, "setintersection": true,
	"setsubtract": true, "setunion": true, "slice": true, "sort": true,
	"split": true, "tolist": true, "toset": true, "values": true,
}

// resolveHCLExpressionType resolves a reference expression — a variable
// reference, a for-value reference or an attribute walk over one of them — to
// its declared type; anything else is unresolvable.
func resolveHCLExpressionType(expression string, env hclEvaluationEnv, forValues map[string]*hclType) *hclType {
	segments := strings.Split(expression, ".")
	for _, segment := range segments {
		if segment == "" || !isHCLIdentifier(segment) {
			return nil
		}
	}
	var current *hclType
	if segments[0] == "var" {
		if len(segments) < 2 {
			return nil
		}
		current = env.variables[segments[1]]
		segments = segments[2:]
	} else {
		current = forValues[segments[0]]
		segments = segments[1:]
	}
	for _, segment := range segments {
		if current == nil || current.attrs == nil {
			return nil
		}
		current = current.attrs[segment]
	}
	return current
}

// parseHCLType parses the declared type expression of a variable into the
// guard's minimal type model.
func parseHCLType(expression string) *hclType {
	expression = strings.TrimSpace(expression)
	switch expression {
	case "string", "number", "bool", "any":
		return &hclType{kind: expression}
	}
	for _, constructor := range []string{"list", "set", "map"} {
		if strings.HasPrefix(expression, constructor+"(") && strings.HasSuffix(expression, ")") {
			return &hclType{kind: constructor, elem: parseHCLType(expression[len(constructor)+1 : len(expression)-1])}
		}
	}
	if strings.HasPrefix(expression, "tuple(") {
		return &hclType{kind: "tuple"}
	}
	if strings.HasPrefix(expression, "object(") {
		inner := strings.TrimSuffix(strings.TrimPrefix(expression, "object("), ")")
		inner = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(inner), "{"), "}"))
		attrs := map[string]*hclType{}
		for _, attribute := range splitTopLevelAttributes(inner) {
			name, value, found := strings.Cut(attribute, "=")
			if !found {
				continue
			}
			attrs[strings.TrimSpace(name)] = parseHCLType(value)
		}
		return &hclType{kind: "object", attrs: attrs}
	}
	if strings.HasPrefix(expression, "optional(") && strings.HasSuffix(expression, ")") {
		inner := expression[len("optional(") : len(expression)-1]
		if comma := topLevelComma(inner); comma >= 0 {
			inner = inner[:comma]
		}
		return parseHCLType(inner)
	}
	return &hclType{kind: "unknown"}
}

// splitTopLevelAttributes splits an object attribute body at top-level
// newlines and commas.
func splitTopLevelAttributes(body string) []string {
	attributes := []string{}
	depth := 0
	start := 0
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case '\n', ',':
			if depth == 0 {
				if strings.TrimSpace(body[start:i]) != "" {
					attributes = append(attributes, body[start:i])
				}
				start = i + 1
			}
		}
	}
	if strings.TrimSpace(body[start:]) != "" {
		attributes = append(attributes, body[start:])
	}
	return attributes
}

// topLevelComma returns the offset of the first comma outside any bracket.
func topLevelComma(expression string) int {
	depth := 0
	for i := 0; i < len(expression); i++ {
		switch expression[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ',':
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// keywordSites returns the offsets of every standalone occurrence of the
// keyword in code position.
func keywordSites(content string, code []bool, keyword string) []int {
	sites := []int{}
	for i := 0; i+len(keyword) <= len(content); i++ {
		if !code[i] || !strings.HasPrefix(content[i:], keyword) {
			continue
		}
		if i > 0 && isHCLIdentifierRune(content[i-1]) {
			continue
		}
		if i+len(keyword) < len(content) && isHCLIdentifierRune(content[i+len(keyword)]) {
			continue
		}
		sites = append(sites, i)
	}
	return sites
}

// hclLabel reads the quoted block label after a block keyword.
func hclLabel(content string, afterKeyword int) (string, int) {
	cursor := skipSpace(content, afterKeyword)
	if cursor >= len(content) || content[cursor] != '"' {
		return "", cursor
	}
	end := cursor + 1
	for end < len(content) && content[end] != '"' {
		end++
	}
	if end >= len(content) {
		return "", cursor
	}
	return content[cursor+1 : end], end + 1
}

// blockBody returns the span of the brace-balanced block body starting at the
// given offset.
func blockBody(content string, code []bool, afterLabel int) [2]int {
	start := -1
	for i := afterLabel; i < len(content); i++ {
		if code[i] && content[i] == '{' {
			start = i
			break
		}
		if code[i] && content[i] == '\n' {
			return [2]int{afterLabel, afterLabel}
		}
	}
	if start < 0 {
		return [2]int{afterLabel, afterLabel}
	}
	depth := 0
	for i := start; i < len(content); i++ {
		if !code[i] {
			continue
		}
		switch content[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return [2]int{start, i + 1}
			}
		}
	}
	return [2]int{start, len(content)}
}

// typeExpressionOf extracts the type expression of a variable block body.
func typeExpressionOf(content string, code []bool, body [2]int) string {
	for _, site := range keywordSites(content[body[0]:body[1]], code[body[0]:body[1]], "type") {
		absolute := body[0] + site
		cursor := skipSpace(content, absolute+len("type"))
		if cursor >= len(content) || content[cursor] != '=' {
			continue
		}
		cursor = skipSpace(content, cursor+1)
		start := cursor
		depth := 0
		for cursor < len(content) {
			r := content[cursor]
			switch r {
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				if depth == 0 {
					return strings.TrimSpace(content[start:cursor])
				}
				depth--
			case '\n':
				if depth == 0 {
					return strings.TrimSpace(content[start:cursor])
				}
			}
			cursor++
		}
		return strings.TrimSpace(content[start:cursor])
	}
	return ""
}

func skipSpace(content string, from int) int {
	for from < len(content) && (content[from] == ' ' || content[from] == '\t' || content[from] == '\n' || content[from] == '\r') {
		from++
	}
	return from
}

func isHCLIdentifierRune(r byte) bool {
	return r == '_' || r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

func isHCLIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		if !isHCLIdentifierRune(value[i]) || value[i] == '-' {
			return false
		}
	}
	return true
}

func normalizeWhitespace(content string) string {
	return strings.Join(strings.Fields(content), " ")
}

func repositoryFiles(t *testing.T, extensions []string) []string {
	t.Helper()
	root := repositoryPath()
	matches := make([]string, 0)
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", ".build", ".terraform", "coverage", "dist", "vendor":
				return filepath.SkipDir
			default:
				return nil
			}
		}
		for _, extension := range extensions {
			if filepath.Ext(path) == extension {
				matches = append(matches, path)
				break
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir(%q) error = %v", root, err)
	}
	sort.Strings(matches)
	return matches
}

func readRepositoryFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(repositoryPath(filepath.FromSlash(path)))
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", path, err)
	}
	return string(content)
}

func repositoryPath(parts ...string) string {
	return filepath.Join(append([]string{"..", ".."}, parts...)...)
}
