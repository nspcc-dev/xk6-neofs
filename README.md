<p align="center">
<img src="./.github/logo.svg#gh-light-mode-only" width="500px" alt="NeoFS">
<img src="./.github/logo-dark.svg#gh-dark-mode-only" width="500px" alt="NeoFS">
</p>
<p align="center">
  <a href="https://go.k6.io/k6">k6</a> extension to test and benchmark <a href="https://fs.neo.org">NeoFS</a> related protocols.
</p>

---
[![License: GPL v3](https://img.shields.io/badge/License-GPLv3-blue.svg)](https://www.gnu.org/licenses/gpl-3.0)

# xk6-neofs

# Build

To build a `k6` binary with this extension, first ensure you have the prerequisites:

- Go
- Git

1. Clone this repository
```shell
git clone https://github.com/nspcc-dev/xk6-neofs
cd xk6-neofs
```

2. Install `xk6` framework for extending `k6`:
```shell
make install_xk6
```

3. Build the binary:
```shell
make build
```

4. Run k6:
```shell
./xk6-neofs run test-script.js
```

# Preset

`scenarios/preset/preset_grpc.js` and `scenarios/preset/preset_s3.js` prepare containers/buckets and unique preloaded objects for the k6 scenarios using `./xk6-neofs`:

```shell
./xk6-neofs run -e WALLET=./wallet.json -e WALLET_CONFIG=./config.yml \
  -e GRPC_ENDPOINTS=192.168.42.10:8080 -e WORKERS=1 -e POLICY="REP 3" \
  -e CONTAINERS=1 -e PRELOAD_OBJ=100 -e SIZE=4 -e OUT=./grpc.json \
  scenarios/preset/preset_grpc.js
```

See [scenarios/run_scenarios.md](./scenarios/run_scenarios.md) for S3 presets and full scenario options.

# API

## Native

Create native client with `connect` method. Arguments:
- neofs storage node endpoint
- hex encoded private key (empty value produces random key)
- dial timeout in seconds (0 for the default value, 5 s): the time connecting
  may take, which includes the request that opens the client's session
- stream timeout in seconds (0 for the default value): the time one message
  of a PUT or GET stream may take. With a value above 0 it is also the limit
  for a request that is not a stream (HEAD, DELETE, every page of a LIST),
  which fails with "context deadline exceeded" when it runs out. With 0 such
  a request has no limit and waits for as long as the node takes

```js
import native from 'k6/x/neofs/native';
const neofs_cli = native.connect("s01.neofs.devenv:8080", "", 0, 0)
```

To load a hex private key from a NEP-6 wallet file (optionally with a `neofs-cli` YAML config, password, or account address):
```js
const key = native.loadWalletKey("./wallet.json", { config: "./config.yml" });
```

### Methods
- `putContainer(params)`. The `params` is a dictionary (e.g. 
  `{acl:'public-read-write',placement_policy:'REP 3',name:'container-name',name_global_scope:'false'}`). 
  Returns dictionary with `success`
  boolean flag, `container_id` string, and `error` string.
- `setBufferSize(size)`. Sets internal buffer size for data upload and 
  download. Default is 64 KiB.
- `put(container_id, headers, payload)`. Returns dictionary with `success` 
  boolean flag, `object_id` string, and `error` string.
- `get(container_id, object_id)`. Returns dictionary with `success` boolean
  flag, and `error` string. A successful get also reports `neofs_obj_get_ttfb`:
  the time from sending the request to the first response byte (the object
  header message), and `neofs_obj_get_ttfb_body`: the time to the first byte of
  the payload, which follows the header.
- `head(container_id, object_id)`. Returns dictionary with `success` boolean
  flag, and `error` string.
- `list(container_id, prefix)`. Lists objects in the container whose `FilePath`
  attribute starts with the prefix, following all pages of the listing. Returns
  dictionary with `success` boolean flag, `count` integer and `error` string.
  Empty `prefix` lists all root objects of the container, that is without
  tombstones, locks, links and the parts of split objects.
- `onsite(container_id, payload)`. Returns NeoFS object instance with prepared
  headers. Invoke `put(headers)` method on this object to upload it into NeoFS.
  It returns dictionary with `success` boolean flag, `object_id` string and
  `error` string.

## S3

Create s3 client with `connect` method. Arguments:
- s3 gateway endpoint

Credentials are taken from default AWS configuration files and ENVs.

```js
import s3 from 'k6/x/neofs/s3';
const s3_cli = s3.connect("http://s3.neofs.devenv:8080")
```

You can also provide additional options:
```js
import s3 from 'k6/x/neofs/s3';
const s3_cli = s3.connect("http://s3.neofs.devenv:8080", {'no_verify_ssl': 'true', 'timeout': '60s'})
```

* `no_verify_ss` - Bool. If `true` - skip verifying the s3 certificate chain and host name (useful if s3 uses self-signed certificates)
* `timeout` - Duration. Set timeout for requests (in http client). If omitted or zero - timeout is infinite.

### Methods
- `createBucket(bucket, params)`. Returns dictionary with `success` boolean flag
  and `error` string. The `params` is a dictionary (e.g. `{acl:'private',lock_enabled:'true',location_constraint:'ru'}`)
- `putBucketVersioning(bucket, status)`. Sets bucket versioning status (`'Enabled'`
  or `'Suspended'`). Returns dictionary with `success` boolean flag and `error` string.
- `put(bucket, key, payload)`. Returns dictionary with `success` boolean flag 
  and `error` string.
- `get(bucket, key)`. Returns dictionary with `success` boolean flag and `error`
  string. A successful get also reports `aws_obj_get_ttfb`: the time from
  starting the GET request to the first byte of the HTTP response, and
  `aws_obj_get_ttfb_body`: the time to the first byte of the response body.
- `head(bucket, key)`. Returns dictionary with `success` boolean flag and `error`
  string.
- `list(bucket, prefix[, params])`. Lists objects in the bucket under the prefix,
  following all pages of the listing. Returns dictionary with `success` boolean
  flag, `count` integer and `error` string. Empty `prefix` lists the whole
  bucket. `params` may set `fetch_owner` to `'true'` to ask for the owner of
  every object, as minio-go clients such as warp always do; the gateway then
  has to look owners up, which makes listings slower.

# Examples

See native protocol and s3 test suit examples in [examples](./examples) dir.

# License

- [GNU General Public License v3.0](LICENSE)
