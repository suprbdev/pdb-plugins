# pdb-plugins

Plugins for [pdbq](https://github.com/suprbdev/pdbq) (GraphQL) and
[pdbr](https://github.com/suprbdev/pdbr) (REST), loaded when the server starts.

| Plugin | What it does |
|---|---|
| [`request_policy`](#request_policy) | requires claims, and allows or denies operations by name |
| [`name_case`](#name_case) | changes the case of field names and REST paths |

They need pdbq 1.10.0 or pdbr 1.8.0, or later. Loading plugins is an experimental
feature of both.

## Install

1. Download the plugin's `.tar.gz`, `checksums.txt` and
   `checksums.txt.sigstore.json` from a
   [release](https://github.com/suprbdev/pdb-plugins/releases).
2. Check them:

   ```console
   $ cosign verify-blob --bundle checksums.txt.sigstore.json \
       --certificate-identity-regexp '^https://github\.com/suprbdev/pdb-plugins/' \
       --certificate-oidc-issuer https://token.actions.githubusercontent.com \
       checksums.txt
   $ sha256sum --check --ignore-missing checksums.txt
   ```

   Or check where an archive was built with the GitHub CLI alone:

   ```console
   $ gh attestation verify request_policy.tar.gz --repo suprbdev/pdb-plugins
   ```

3. Unpack it where the server can read it: `tar -xzf request_policy.tar.gz -C /plugins`.
   In a container, mount that directory read-only.
4. Load it. The hash is the one of `request_policy/plugin.yaml` in `checksums.txt`,
   which `pdbq plugins inspect /plugins/request_policy` prints too:

   ```yaml
   plugins:
     load:
       - path: /plugins/request_policy
         sha256: "<hash of request_policy/plugin.yaml>"
         allow: [request]
         settings:
           required_claims: [tenant]
   ```

`pdbq config validate` and `pdbr config validate` check the hash and the types of the
settings. A setting with a wrong value, such as a rule that does not parse, stops the
server when it starts, with a message that says why.

## request_policy

Refuses operations that lack a claim, or that its rules do not allow. Clients get the
code `operation_rejected` with the reason `missing_claim` or `not_allowed`.

| Setting | Meaning |
|---|---|
| `required_claims` | claims every operation must have, not empty |
| `allow` | when set, the only operations allowed |
| `deny` | operations refused, also when `allow` lists them |

At least one is required. Load it with `allow: [request]`.

A rule is `TYPE:TARGET`. `*` stands for any type, and for any characters in a target.

| | Types | Targets |
|---|---|---|
| pdbq | `query`, `mutation`, `subscription` | root fields: `allUsers`, `createUser` |
| pdbr | `GET` (also for `HEAD`), `POST`, `PUT`, `PATCH`, `DELETE` | resources: `users`; functions: `rpc/feed` |

```yaml
settings:
  required_claims: [tenant]
  allow: ["query:*", "mutation:create*"]
  deny: ["query:__*"]
```

This refuses introspection (`__schema`, `__type`) and every mutation that does not
create something. Every root field of an operation must be allowed. `__typename` always
is.

> **Rules match the names that clients use,** after any plugin or smart comment has
> changed them. When `name_case` serves `order_line` as `/order-line`,
> `deny: ["GET:order_line"]` no longer matches anything, and nothing warns about it.
> Write `GET:order-line`, and check the rules again when you change names.

> **This is not access control.** The plugin sees root fields and the resource
> addressed, not what is nested in them. With `deny: ["query:allSecrets"]`, a client
> can still read secrets through a relation of another table, through the `query` field
> of a mutation's payload in pdbq, or by embedding them with `select=` in pdbr. Use
> roles, grants and row-level security to decide who may read what.

## name_case

Changes the case of generated names.

| Setting | Default | Values | Names |
|---|---|---|---|
| `fields` | `camel` | `camel`, `snake`, `keep` | columns, computed columns and relations |
| `paths` | `keep` | `kebab`, `camel`, `snake`, `keep` | resource and function paths, in pdbr only |

Load it with `allow: [names]`.

- **pdbr** uses the names of the database, so `fields: camel` turns `unit_price` into
  `unitPrice`, and `paths: kebab` serves `order_line` as `/order-line`. Filters,
  `select=`, `order=`, request bodies and the OpenAPI document follow.
- **pdbq** uses camel case already. `fields: snake` turns `unitPrice` into `unit_price`.
  Root fields, types, arguments and enum values keep their names.

Underscores at the start and end of a name stay, and so does one between two digits. A
run of capitals is one word: `userURL` becomes `user_url`.

> **Two columns can end up with one name,** such as `a_b` and `aB` under `camel`. The
> server keeps the first, leaves the other out of the API and logs a warning. Rename one
> with a `@name` smart comment.

Names are part of your API: turning this on for an existing one breaks its clients.

## Develop

```console
$ make test        # unit tests
$ make build       # dist/<plugin>/ and dist/<plugin>.tar.gz
$ make test-e2e    # the built plugins in the released images, needs Docker
```

A plugin is a directory with a `plugin.yaml` and a Go program using the
[SDK](https://pkg.go.dev/github.com/suprbdev/pdbcore/plugin/wasm/guest). `make build`
writes the module's hash into the `plugin.yaml` it puts in `dist`. The
[design](https://github.com/suprbdev/pdbcore/blob/main/docs/plugins-design.md) has the
whole contract.

Builds are reproducible: the same source and Go version give the same hashes.

To release, set the version in every `plugin.yaml`, move the "Unreleased" notes in
[CHANGELOG.md](CHANGELOG.md) under it, and run `make release` on `main`.

## License

[MIT](LICENSE)
