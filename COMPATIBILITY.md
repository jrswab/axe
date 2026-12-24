# Compatibility Policy

This file is the compatibility promise for axe v1 releases. It follows Go 1 style: every v1 release keeps the rules below, and a change that breaks them waits for a new major version.

## pkg/runner exported API

- No exported identifier is removed or changed in v1.
- Additions are allowed.
- Callers should use keyed struct literals, so that added fields do not break them.
- Exported structs that are comparable remain comparable throughout v1, including for `==`, map keys, and generic `comparable` constraints. Added fields may change equality results, so equality semantics are not guaranteed stable. As in Go generally, comparing values with interface fields can panic if their dynamic values are not comparable.

## CLI flags and exit codes

- Changes are additive only. New flags and new exit codes may be added.
- Existing flags, their meaning, and existing exit codes are not removed or changed in v1.

## Agent TOML keys

- Changes are additive only. New keys may be added.
- Existing keys, their meaning, and their accepted values are not removed or changed in v1.

## `--json` output fields

- Changes are additive only. New fields may be added.
- Existing fields keep their names, types, and meaning in v1.

## Default runtime behavior

- Default runtime behavior is unchanged except for documented bug fixes.

## Behavior changes are opt-in

- New behavior is opt-in through a new TOML key or a new `Options` field.
- The zero value of every new key or field keeps today's behavior.
- No GODEBUG-style switch is used in v1.

## Diagnostic output

- Human-readable stderr diagnostics, including `--verbose` output, are not part of the compatibility contract. Their wording, lines, and order may change in any v1 release.
- Output enabled by `--verbose` (`Options.Verbose`) is already opt-in, so new verbose diagnostics need no new TOML key or `Options` field.
- Scripts should read `--json` fields, not stderr text.

## Enforcement

- `make apidiff` compares `pkg/runner` against the `v1.11.0` tag. It runs in `make check` and in the `apidiff` CI job in `.github/workflows/go.yml`.
- The check is invoked as `go run golang.org/x/exp/cmd/apidiff@v0.0.0-20261106192419-47ce03d25ef0`. The concrete pin is recorded in the `Makefile`; the tool is not added to `go.mod`.
- The gate fails on any incompatible report and on any tool or package-load error.
- The fixed baseline cannot detect removal of symbols introduced after v1.11.0. Adding a second comparison against the latest v1 release is deferred to the next release; it is not yet enforced. Targeted compile-time assertions guard the currently comparable structs, not arbitrary API removals.

## Deprecation

- In v1, a symbol, key, flag, or field is deprecated, never removed.
- Removal waits for `/v2`.

## Recorded exceptions

The temperature change shipped before this policy; the Go minimum increase was introduced alongside it and its floor patched in this repair. These exceptions are recorded here and are not reverted.

1. **1.11.0 `temperature = 0` behavior change.** OpenAI and Atlas Cloud send `"temperature": 0` when agent TOML sets `temperature = 0`. This shipped in a minor release with no opt-out. See the 1.11.0 entry in `CHANGELOG.md`.
2. **Minimum Go raised to 1.26.11.** Milestone 000 raised the `go` directive to 1.26.0; this repair raises it to 1.26.11. Without an explicit `toolchain` directive, the `go` directive implies a `go1.26.11` toolchain preference. The prior minimum was 1.25.0. Importers using a Go version older than 1.26.11 cannot build `pkg/runner` without switching toolchains.
3. **Untrusted auto-discovered project agent configs by default.** Configs auto-discovered from `<cwd>/axe/agents/` and `<workdir>/axe/agents/` (including sub-agents) are untrusted by default and confined to their project root; MCP header `${ENV}` expansion is rejected and MCP hosts must be public. The new `--trust-project-agents` CLI flag and `Options.TrustProjectAgents` field restore the prior behavior. This is a safe-direction deviation from "the zero value of every new field keeps today's behavior": the zero value keeps the new untrusted default, and trusted global, `--agents-dir`, and `Options.AgentsDirs` configs are unchanged.
