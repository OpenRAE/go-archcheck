# Check a small Go module

In this tutorial, you will run a check that passes. Then you will change one Go file and see a finding.

Use a POSIX shell and [install `archcheck` from the checkout](check-module.md#install-from-a-source-checkout).
This tutorial requires no GitHub token.

## Create the module

Make a temporary directory for the exercise.
Create a Go module with one package directory and one model directory.

```sh
demo_dir=$(mktemp -d) &&
    cd "$demo_dir" &&
    go mod init example.com/m &&
    mkdir -p internal/core architecture
```

After these commands succeed, create the model and the Go file.

```sh
cat > architecture/model.yaml <<'EOF'
version: 1
module: example.com/m
system:
  id: m
  name: M
  description: A system.
people: []
external_systems: []
relationships: []
containers:
  - id: app
    name: App
    technology: Go
    description: The application.
layers:
  - id: core
    directory: internal/core
    description: The core.
    uses: []
    external: []
components: []
test_modules: []
rules:
  - id: no-env
    description: The core reads no environment variable.
    scope:
      layers: [core]
      test_files: false
    forbid_symbols: [os.Getenv]
    fix: Pass the value in.
EOF
cat > internal/core/core.go <<'EOF'
package core

// Name returns the name of the core.
func Name() string { return "core" }
EOF
```

The `core` layer contains the `internal/core` package. The `no-env` rule forbids uses of `os.Getenv` in this layer.

## Run a check that passes

Run the checker from the directory with `go.mod`.

```sh
archcheck
```

The checker exits with status `0` and prints this line to standard output.

```text
archcheck: no findings
```

## Make the checker report a finding

Replace `internal/core/core.go` with a file that calls `os.Getenv`.

```sh
cat > internal/core/core.go <<'EOF'
package core

import "os"

// Name returns the name from the environment.
func Name() string { return os.Getenv("NAME") }
EOF
```

Run the checker again. Print its exit status.

```sh
status=0
archcheck || status=$?
printf '%s\n' "$status"
```

The checker prints the file and line, the rule ID, the fix message, and the finding count to standard error.

```text
internal/core/core.go:6: no-env: use of os.Getenv breaks the rule: The core reads no environment variable.
	fix: Pass the value in.
archcheck: 1 finding
```

The final command prints `1`, the exit status of `archcheck`.

To check your own module, see the [task guide](check-module.md).
