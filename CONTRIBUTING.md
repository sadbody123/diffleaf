# Contributing to Diffleaf

Open a pull request from a fork. The repository owner, [@sadbody123](https://github.com/sadbody123), reviews changes to every path. New commits dismiss earlier approvals. Please keep each proposal focused on one reproducible problem.

Good first contributions include a small JSON or CSV fixture that exposes an incorrect diff, a clearer message for a blocked update, or a report improvement that also works offline on a narrow screen. Share only synthetic or redistributable sample data. Use the [private reporting channel](SECURITY.md) for security issues.

With Go 1.26 and Git, run the following in a clone. The Action integration tests also use Bash and GNU coreutils on Linux or Git Bash on Windows.

```sh
go test ./...
go vet ./...
go run ./cmd/diffleaf dataset demo --out review-demo
```

For report changes, check both HTML files in the demo directory with the network disconnected. For a new example, include the expected record keys and one input that should be rejected. Please include what you tested in your PR. Contributions use the repository's [AGPL-3.0-only license](LICENSE).
