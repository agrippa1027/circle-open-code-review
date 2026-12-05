# circles-open-code-review

Circles Python wrapper for the [OpenCodeReview](https://github.com/alibaba/open-code-review) CLI. The PyPI project name is `circles-open-code-review`. The import name stays `opencodereview`.

`pip install` does not compile Go and does not download a binary. The wheel for the current platform already contains this repository's release CLI. After install, the package is both a library and an `ocr` command. That binary includes `ocr group`.

The package version is the CLI release bundled in the wheel. `1.14.8.post1` contains the `v1.14.8.post1` binary. `OCR_BINARY` selects a different executable. `OCR_VERSION` only applies to an editable install that has no bundled binary.

## Install

```bash
pip install circles-open-code-review
```

From this repository, for development:

```bash
pip install -e python
```

Git 2.41 or newer is required by the CLI itself. `review` and `scan` also need a configured model provider. `delegate` does not.

## Use it from Python

```python
import opencodereview

result = opencodereview.review(repo=".", from_ref="main")
print(result.status, result.session_id)
for comment in result.comments:
    where = comment.path if comment.file_level else f"{comment.path}:{comment.start_line}"
    print(f"{where} [{comment.severity}] {comment.content}")
```

Hold a `Client` when you call it more than once, or when you want an isolated config directory:

```python
from opencodereview import CLIError, Client

client = Client(ocr_home="/var/lib/myapp/ocr")
try:
    result = client.review(
        repo="/srv/repo",
        commit="HEAD",
        background="Adding rate limiting to the login API",
        provider="anthropic",
        model="claude-opus-4-6",
    )
except CLIError as exc:
    print(exc.returncode, exc.stderr)
    if exc.parsed:
        print(exc.parsed.get("status"))
else:
    print(result.summary.comments if result.summary else 0)
```

`from_ref` is the CLI `--from` flag. `timeout` is `--timeout` in minutes. `process_timeout` is the wall-clock limit of the subprocess, in seconds. They are different knobs.

A non-zero exit raises `CLIError`. A budget-only partial review can still exit 0; check `result.status` before treating the comment list as complete. Known status values are in `opencodereview.KNOWN_STATUSES`. The set is open.

Per-comment model reasoning (`thinking`) is stripped. Do not render `result.raw` to end users if you previously captured raw CLI stdout yourself; this wrapper removes that field from the stored document.

### Other calls

```python
preview = client.review_preview(repo=".", from_ref="main")
scan = client.scan(repo=".", path=["internal/agent"])
group = client.group_preview(manifest="group.json")
spec = client.delegate_preview(repo=".", from_ref="main")
rules = client.delegate_rules(["internal/agent/agent.go"], repo=".")
```

`delegate_preview` and `delegate_rules` do not call a model. Use `client.run` or `client.run_json` for commands that do not have a typed method. Interactive setup (`ocr config`) should be run from the console script, not from `run`, because it expects a terminal.

`stream_stderr=True` shows CLI progress on the terminal while stdout is still captured. Otherwise stderr is kept on the result, and on `CLIError.stderr` when the process fails.

The calls block. From async code:

```python
result = await asyncio.to_thread(lambda: client.review(repo=".", from_ref="main"))
```

## CLI

```bash
ocr --install          # print the bundled binary path
ocr version
ocr config provider
ocr review --from main
```

`ocr --install` is handled by this wrapper. Every other command is the native CLI.

## Where the binary comes from

Resolution order:

1. `Client(binary=...)`
2. `OCR_BINARY` (same variable the in-repo ACP adapter uses)
3. the binary bundled in the installed wheel, `opencodereview/_vendor/opencodereview`
4. a native `opencodereview` or `ocr` on `PATH`, only when `OCR_USE_PATH=1`
5. a verified download of the pinned GitHub release, only when this install has no bundled binary

A PyPI install stops at step 3. It does not contact GitHub. Step 5 is the fallback for `pip install -e python` when you have not set `OCR_BINARY`.

Useful environment variables:

| Variable | Purpose |
| --- | --- |
| `OCR_BINARY` | Use this executable instead of the bundled one |
| `OCR_VERSION` | Release to download for an editable install, for example `1.14.8` |
| `OCR_CACHE_DIR` | Where a fallback download is stored |
| `OCR_USE_PATH` | `1` to accept a native binary already on `PATH` |
| `OCR_RELEASE_URL` | Asset URL pattern for a fork |
| `OCR_CHECKSUM_URL` | Checksum URL pattern for a fork |
| `OCR_HOME` | CLI config and session directory; must be absolute |

Fork URL patterns accept `{version}`, `{os}`, `{arch}`, `{ext}`, and `{filename}`. The checksum URL uses `{version}`. Both must be `https://`. Checksum verification stays on.

A local build from this repository:

```bash
make build
export OCR_BINARY="$PWD/dist/opencodereview"
```

## Publish to PyPI

Tag pushes to this repository publish `circles-open-code-review` with `.github/workflows/publish-pypi.yml`. The tag is the package version. `v1.14.8.post1` publishes package `1.14.8.post1` and packs the `v1.14.8.post1` release binaries into the wheels. Do not tag a version until that release has these six assets:

- `opencodereview-linux-amd64`
- `opencodereview-linux-arm64`
- `opencodereview-darwin-amd64`
- `opencodereview-darwin-arm64`
- `opencodereview-windows-amd64.exe`
- `opencodereview-windows-arm64.exe`

The workflow checks that list, verifies `sha256sum.txt`, and uploads platform wheels only. There is no sdist and no `py3-none-any` wheel. One package is enough: `pip` selects the wheel that matches the installer. A second distribution would only help if the wrapper were useful without the CLI.

The Linux binaries are static, so each one is published twice, under `manylinux_2_17` and `musllinux_1_1`. The macOS binaries require macOS 13, which is the deployment target recorded in the release binary. Wheels:

- `py3-none-manylinux_2_17_x86_64`
- `py3-none-musllinux_1_1_x86_64`
- `py3-none-manylinux_2_17_aarch64`
- `py3-none-musllinux_1_1_aarch64`
- `py3-none-macosx_13_0_x86_64`
- `py3-none-macosx_13_0_arm64`
- `py3-none-win_amd64`
- `py3-none-win_arm64`

Before the first tag, add a trusted publisher on the `circles-open-code-review` project. Do not create an API token.

- Owner: `agrippa1027`
- Repository: `circle-open-code-review`
- Workflow: `publish-pypi.yml`
- Environment: `pypi`

If the project does not exist yet, add that as a pending publisher. The workflow file has to be on the commit you tag. A tag pushed before this workflow exists will not publish.

A manual run can publish the selected tag to TestPyPI instead. That needs a second trusted publisher with the same workflow name and environment `testpypi`. The manual form defaults to TestPyPI so a click does not consume a real version. PyPI versions cannot be replaced.

## Tests

From the repository root:

```bash
make python-test
```

Or from `python/`:

```bash
PYTHONPATH=src python -m unittest discover -s tests -v
```

## License

Apache-2.0. The CLI binary bundled in the wheel is this repository's release and remains under the same license.
