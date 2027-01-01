package checkers

// Checker is a free checker that writes the standard findings file (SARIF).
type Checker struct {
	Name string
	// Finds is what it looks for, in a few words.
	Finds   string
	License string
	Home    string
	// Command leaves the findings file under out/. It exits 0 when all it did
	// was find something, and fails when it could not run.
	Command string
	// Needs is what the command needs first, and empty when that is nothing.
	Needs string
	// Driver is the name it gives itself in the file, which is how the map
	// tells that it ran.
	Driver string
	// Languages and Files are what it reads: languages by name, and other
	// files by a pattern of their name, or of their path when it holds a
	// slash. With neither, it reads any file.
	Languages, Files []string
	// Wide says it is for no one language, so it is named after those that are.
	Wide bool
}

// languages are the patterns that tell a file's language by its name.
var languages = map[string][]string{
	"C":          {"*.c", "*.h"},
	"C#":         {"*.cs"},
	"C++":        {"*.cc", "*.cpp", "*.cxx", "*.hpp", "*.hh"},
	"Go":         {"*.go"},
	"Java":       {"*.java"},
	"JavaScript": {"*.js", "*.jsx", "*.mjs", "*.cjs"},
	"Kotlin":     {"*.kt", "*.kts"},
	"PHP":        {"*.php"},
	"Python":     {"*.py", "*.pyi"},
	"Ruby":       {"*.rb"},
	"Rust":       {"*.rs"},
	"Swift":      {"*.swift"},
	"Terraform":  {"*.tf"},
	"TypeScript": {"*.ts", "*.tsx", "*.mts", "*.cts"},
	"shell":      {"*.sh"},
}

// list is every checker Caliper can name. One joins it only after someone
// ran its command and Caliper read the file it left, with findings and with
// none.
var list = []Checker{
	{
		Name: "golangci-lint", Finds: "unchecked errors, suspicious code, and unused code", License: "GPL-3.0",
		Home:      "https://github.com/golangci/golangci-lint",
		Command:   "golangci-lint run --issues-exit-code=0 --output.sarif.path=out/golangci-lint.sarif ./...",
		Driver:    "golangci-lint",
		Languages: []string{"Go"},
	},
	{
		Name: "oxlint", Finds: "likely mistakes", License: "MIT",
		Home:      "https://github.com/oxc-project/oxc",
		Command:   "oxlint --format=sarif > out/oxlint.sarif",
		Needs:     "its rules left as warnings, as they come, since one set to error fails the command; where ESLint is in use, skip this one",
		Driver:    "oxlint",
		Languages: []string{"TypeScript", "JavaScript"},
	},
	{
		Name: "ESLint", Finds: "what the rules you choose for it name", License: "MIT",
		Home:      "https://github.com/eslint/eslint",
		Command:   "./node_modules/.bin/eslint . --format @microsoft/eslint-formatter-sarif --output-file out/eslint.sarif || [ $? -eq 1 ]",
		Needs:     "an eslint.config.js, and the packages eslint and @microsoft/eslint-formatter-sarif; where oxlint is in use, skip this one",
		Driver:    "ESLint",
		Languages: []string{"TypeScript", "JavaScript"},
	},
	{
		Name: ".NET analyzers", Finds: "compiler warnings, and security and quality rules", License: "MIT",
		Home:      "https://github.com/dotnet/sdk",
		Command:   "dotnet build --no-incremental",
		Needs:     "a solution at the top, and beside it a Directory.Build.props whose PropertyGroup holds <AnalysisLevel>latest-recommended</AnalysisLevel> and <ErrorLog>$(MSBuildThisFileDirectory)out/$(MSBuildProjectName).sarif,version=2.1</ErrorLog>",
		Driver:    "Microsoft (R) Visual C# Compiler",
		Languages: []string{"C#"},
	},
	{
		Name: "clippy", Finds: "common mistakes in Rust", License: "MIT or Apache-2.0",
		Home:      "https://github.com/rust-lang/rust-clippy",
		Command:   "cargo clippy --quiet --message-format=json -- --cap-lints warn > out/clippy.json && clippy-sarif --input out/clippy.json --output out/clippy.sarif",
		Needs:     "clippy-sarif (MIT), from https://github.com/psastras/sarif-rs",
		Driver:    "clippy",
		Languages: []string{"Rust"},
	},
	{
		Name: "Ruff", Finds: "undefined and unused names, and likely mistakes", License: "MIT",
		Home:      "https://github.com/astral-sh/ruff",
		Command:   "ruff check --exit-zero --output-format sarif --output-file out/ruff.sarif",
		Driver:    "ruff",
		Languages: []string{"Python"},
	},
	{
		Name: "Bandit", Finds: "common security mistakes in Python", License: "Apache-2.0",
		Home:      "https://github.com/PyCQA/bandit",
		Command:   "bandit -r . -x ./.venv,./out --exit-zero -f sarif -o out/bandit.sarif",
		Needs:     "the package bandit[sarif]",
		Driver:    "Bandit",
		Languages: []string{"Python"},
	},
	{
		Name: "tflint", Finds: "mistakes and unused declarations in Terraform", License: "MPL-2.0",
		Home:      "https://github.com/terraform-linters/tflint",
		Command:   "tflint --recursive --force --format=sarif > out/tflint.sarif",
		Driver:    "tflint",
		Languages: []string{"Terraform"},
	},
	{
		Name: "Checkov", Finds: "unsafe infrastructure settings", License: "Apache-2.0",
		Home:      "https://github.com/bridgecrewio/checkov",
		Command:   "checkov --directory . --soft-fail --quiet --output sarif --output-file-path out/checkov",
		Driver:    "Checkov",
		Languages: []string{"Terraform"},
	},
	{
		Name: "PMD", Finds: "likely bugs and poor practice in Java", License: "BSD style",
		Home:      "https://github.com/pmd/pmd",
		Command:   "pmd check --dir . --rulesets rulesets/java/quickstart.xml --format sarif --report-file out/pmd.sarif --no-fail-on-violation --no-progress",
		Needs:     "Java",
		Driver:    "PMD",
		Languages: []string{"Java"},
	},
	{
		Name: "detekt", Finds: "likely bugs and poor practice in Kotlin", License: "Apache-2.0",
		Home:      "https://github.com/detekt/detekt",
		Command:   "java -jar detekt-cli-all.jar --input . --base-path . --max-issues -1 --report sarif:out/detekt.sarif",
		Needs:     "Java, and the detekt-cli jar of its release that ends in -all",
		Driver:    "detekt",
		Languages: []string{"Kotlin"},
	},
	{
		Name: "Cppcheck", Finds: "memory errors, leaks, and reads out of bounds", License: "GPL-3.0",
		Home:      "https://github.com/cppcheck-opensource/cppcheck",
		Command:   "cppcheck --enable=warning,performance,portability --output-format=sarif --output-file=out/cppcheck.sarif .",
		Driver:    "Cppcheck",
		Languages: []string{"C", "C++"},
	},
	{
		Name: "RuboCop", Finds: "likely mistakes and style in Ruby", License: "MIT",
		Home:      "https://github.com/rubocop/rubocop",
		Command:   "rubocop --require code_scanning --format CodeScanning::SarifFormatter --fail-level F --out out/rubocop.sarif",
		Needs:     "the gem code-scanning-rubocop (MIT)",
		Driver:    "RuboCop",
		Languages: []string{"Ruby"},
	},
	{
		Name: "Psalm", Finds: "type errors and undefined names in PHP", License: "MIT",
		Home:      "https://github.com/vimeo/psalm",
		Command:   "php psalm.phar --no-cache --report=out/psalm.sarif || [ $? -eq 2 ]",
		Needs:     "a psalm.xml, and psalm.phar from its release",
		Driver:    "Psalm",
		Languages: []string{"PHP"},
	},
	{
		Name: "SwiftLint", Finds: "unsafe casts and style in Swift", License: "MIT",
		Home:      "https://github.com/realm/SwiftLint",
		Command:   "swiftlint lint --lenient --reporter sarif --output out/swiftlint.sarif",
		Driver:    "SwiftLint",
		Languages: []string{"Swift"},
	},
	{
		Name: "ShellCheck", Finds: "likely mistakes in shell scripts", License: "GPL-3.0",
		Home:      "https://github.com/koalaman/shellcheck",
		Command:   "{ shellcheck --format=json $(git ls-files '*.sh') > out/shellcheck.json || [ $? -eq 1 ]; } && shellcheck-sarif --input out/shellcheck.json --output out/shellcheck.sarif",
		Needs:     "shellcheck-sarif (MIT), from https://github.com/psastras/sarif-rs, and no space in a script's name",
		Driver:    "shellcheck",
		Languages: []string{"shell"},
	},
	{
		Name: "hadolint", Finds: "mistakes and poor practice in Dockerfiles", License: "GPL-3.0",
		Home:    "https://github.com/hadolint/hadolint",
		Command: "git ls-files -z '*Dockerfile' | xargs -0 hadolint --no-fail --format sarif > out/hadolint.sarif",
		Driver:  "Hadolint",
		Files:   []string{"*Dockerfile"},
	},
	{
		Name: "zizmor", Finds: "security holes in GitHub Actions workflows", License: "MIT",
		Home:    "https://github.com/zizmorcore/zizmor",
		Command: "zizmor --offline --no-exit-codes --format sarif . > out/zizmor.sarif",
		Driver:  "zizmor",
		Files:   []string{".github/workflows/*.yml", ".github/workflows/*.yaml"},
	},
	{
		Name: "Opengrep", Finds: "security flaws, by your own rules, with data followed across files", License: "LGPL-2.1",
		Home:      "https://github.com/opengrep/opengrep",
		Command:   "opengrep scan --config rules --enable-interfile --sarif-output=out/opengrep.sarif .",
		Needs:     "the repository's own security rules in rules/, since it brings none; it follows data across files only for a taint rule whose options set interfile: true",
		Driver:    "Opengrep",
		Languages: []string{"C", "C#", "C++", "Go", "Java", "JavaScript", "Kotlin", "PHP", "Python", "Ruby", "Rust", "Swift", "Terraform", "TypeScript"},
		Wide:      true,
	},
	{
		Name: "OSV-Scanner", Finds: "known weaknesses in dependencies", License: "Apache-2.0",
		Home:    "https://github.com/google/osv-scanner",
		Command: "osv-scanner scan source --recursive --format sarif --output-file out/osv.sarif . || [ $? -eq 1 ]",
		Needs:   "the network",
		Driver:  "osv-scanner",
		Files:   []string{"go.mod", "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "packages.lock.json", "requirements.txt", "poetry.lock", "uv.lock", "Pipfile.lock", "Cargo.lock", "pom.xml", "Gemfile.lock", "composer.lock"},
		Wide:    true,
	},
	{
		Name: "gitleaks", Finds: "secrets in the files", License: "MIT",
		Home:    "https://github.com/gitleaks/gitleaks",
		Command: "gitleaks dir . --redact --report-format sarif --report-path out/gitleaks.sarif --exit-code 0",
		Driver:  "gitleaks",
		Wide:    true,
	},
}
