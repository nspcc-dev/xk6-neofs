---

# How to execute scenarios

## Common options for gRPC, HTTP, S3 scenarios:

Scenarios `grpc.js`, `http.js` and `s3.js` support the following options:
  * `DURATION` - duration of scenario in seconds.
  * `READERS` - number of VUs performing read operations.
  * `STATERS` - number of VUs performing stat (HEAD) operations (gRPC and S3 scenarios only).
  * `WRITERS` - number of VUs performing write operations.
  * `REGISTRY_FILE` - if set, all produced objects will be stored in database for subsequent verification. Database file name will be set to the value of `REGISTRY_FILE`.
  * `WRITE_OBJ_SIZE` - object size in kb for write(PUT) operations.
  * `PREGEN_JSON` - path to json file with pre-generated containers and objects (in case of http scenario we use json pre-generated for grpc scenario).
  * `SLEEP_WRITE` - time interval (in seconds) between writing VU iterations.
  * `SLEEP_READ` - time interval (in seconds) between reading VU iterations.
  * `SLEEP_STAT` - time interval (in seconds) between statting VU iterations (gRPC and S3 scenarios only).
  * `SELECTION_SIZE` - size of batch to select for deletion (default: 1000).

Examples of how to use these options are provided below for each scenario.

Preset scenarios (`scenarios/preset/preset_s3.js` and `scenarios/preset/preset_grpc.js`) run directly with `./xk6-neofs run` and generate unique object payloads via `k6/x/neofs/datagen`. `preset_s3.js` reads the same AWS credentials as AWS CLI (`aws configure` or `AWS_*` environment variables).

Common preset options:
  * `SIZE` - uploaded object size in KiB (`>= 0`).
  * `PRELOAD_OBJ` - number of objects to preload per container/bucket (`>= 0`).
  * `OUT` - output JSON file path.
  * `WORKERS` - number of concurrent VUs (default: `50`).
  * `UPDATE` - `true`/`false` (default: `false`). When `true`, reuses existing `containers`/`buckets` from `OUT` instead of creating new ones.
  * `MAX_DURATION` - maximum preset run duration (default: `24h`).

## gRPC

1. Create pre-generated containers or objects:

The tests will use all pre-created containers for PUT operations and all pre-created objects for READ operations.

```shell
$ ./xk6-neofs run -e SIZE=1024 -e CONTAINERS=1 -e OUT=grpc.json -e GRPC_ENDPOINTS=host1:8080,host2:8080 -e PRELOAD_OBJ=500 -e POLICY="REP 2 IN X CBF 1 SELECT 2 FROM * AS X" -e WALLET=./wallet.json -e WALLET_CONFIG=./config.yml scenarios/preset/preset_grpc.js
```
  * `GRPC_ENDPOINTS` - NeoFS gRPC endpoints in `host:port` form. Comma-separated list spreads container creates and object puts across nodes.
  * `CONTAINERS` - number of containers to create (ignored when `UPDATE=true`).
  * `POLICY` - container placement policy (default: `"REP 2 IN X CBF 2 SELECT 2 FROM * AS X"`).
  * `WALLET` - path to a NEP-6 wallet file.
  * `WALLET_CONFIG` - path to a `neofs-cli` YAML config file (`password`, optional `address`).
  * `WALLET_PASSWORD` - wallet password (overrides `WALLET_CONFIG`).
  * `WALLET_ADDRESS` - account address inside the wallet (overrides `WALLET_CONFIG`).
  * `PRIVATE_KEY` - hex-encoded private key (alternative to `WALLET`).
  * `DIAL_TIMEOUT` - timeout to connect to a node in seconds (default: `5`).
  * `STREAM_TIMEOUT` - stream timeout in seconds (default: `60`).
2. Execute scenario with options:

```shell
$ ./k6 run -e DURATION=60 -e WRITE_OBJ_SIZE=8192 -e READERS=20 -e WRITERS=20 -e DELETERS=30 -e DELETE_AGE=10 -e REGISTRY_FILE=registry.bolt -e GRPC_ENDPOINTS=host1:8080,host2:8080 -e PREGEN_JSON=./grpc.json scenarios/grpc.js
```

Options (in addition to the common options):
  * `GRPC_ENDPOINTS` - GRPC endpoints of neoFS in format `host:port`. To specify multiple endpoints separate them by comma.
  * `ENDPOINT_SELECTION` - endpoint selection algorithm. Possible values: `random` (default) picks an endpoint for each request, `round-robin` assigns one endpoint per VU; any other value is an error.
  * `BUCKET_SELECTION` - container selection algorithm for VU's object write and read operations. Possible values: `random` (default), `round-robin`; any other value is an error.
  * `LISTERS` - number of VUs performing list operations.
  * `SLEEP_LIST` - time interval (in seconds) between listing VU iterations.
  * `LIST_PREFIX` - prefix to list. The default is empty, which lists the whole container. One LIST iteration follows all pages, so its duration grows with the number of objects.
  * `DELETERS` - number of VUs performing delete operations (using deleters requires that options `DELETE_AGE` and `REGISTRY_FILE` are specified as well).
  * `DELETE_AGE` - age of object in seconds before which it can not be deleted. This parameter can be used to control how many objects we have in the system under load.
  * `SLEEP_DELETE` - time interval (in seconds) between deleting VU iterations.
  * `DIAL_TIMEOUT` - timeout to connect to a node, which includes opening the session (in seconds).
  * `STREAM_TIMEOUT` - timeout for a single stream message for `PUT`/`GET` operations, and for a `HEAD`, a `DELETE` and every page of a `LIST` (in seconds).

## HTTP

1. Create pre-generated containers or objects:

There is no dedicated script to preset HTTP scenario, so we use the same script as for gRPC:
```shell
$ ./xk6-neofs run -e SIZE=1024 -e CONTAINERS=1 -e OUT=grpc.json -e GRPC_ENDPOINTS=host1:8080,host2:8080 -e PRELOAD_OBJ=500 -e WALLET=./wallet.json -e WALLET_CONFIG=./config.yml scenarios/preset/preset_grpc.js
```

2. Execute scenario with options:

```shell
$ ./k6 run -e DURATION=60 -e WRITE_OBJ_SIZE=8192 -e READERS=10 -e WRITERS=20 -e REGISTRY_FILE=registry.bolt -e HTTP_ENDPOINTS=host1:8888,host2:8888 -e PREGEN_JSON=./grpc.json scenarios/http.js
```

Options (in addition to the common options):
  * `HTTP_ENDPOINTS` - endpoints of HTTP gateways in format `host:port`. To specify multiple endpoints separate them by comma.

## S3

1. Create s3 credentials:

```shell
$ neofs-s3-authmate issue-secret --wallet wallet.json --peer host1:8080 --gate-public-key 03d33a2cc7b8daaa5a3df3fccf065f7cf1fc6a3279efc161fcec512dcc0c1b2277 --gate-public-key 03ff0ad212e10683234442530bfd71d0bb18c3fbd6459aba768eacf158b0c359a2 --gate-public-key 033ae03ff30ed3b6665af69955562cfc0eae18d50e798ab31f054ee22e32fee993 --gate-public-key 02127c7498de0765d2461577c9d4f13f916eefd1884896183e6de0d9a85d17f2fb --bearer-rules rules.json  --container-placement-policy "REP 1 IN X CBF 1 SELECT 1 FROM * AS X" --container-policy ./scenarios/files/policy.json

Enter password for wallet.json > 
{
  "access_key_id": "38xRsCTb2LTeCWNK1x5dPYeWC1X22Lq4ahKkj1NV6tPk0Dack8FteJHQaW4jkGWoQBGQ8R8UW6CdoAr7oiwS7fFQb",
  "secret_access_key": "e671e353375030da3fbf521028cb43810280b814f97c35672484e303037ea1ab",
  "owner_private_key": "48e83ab313ca45fe73c7489565d55652a822ef659c75eaba2d912449713f8e58",
  "container_id": "38xRsCTb2LTeCWNK1x5dPYeWC1X22Lq4ahKkj1NV6tPk"
}
```

Run `aws configure`.

2. Create pre-generated buckets or objects:

The tests will use all pre-created buckets for PUT operations and all pre-created objects for READ operations.

```shell
$ ./xk6-neofs run -e SIZE=1024 -e BUCKETS=1 -e OUT=s3_1024kb.json -e S3_ENDPOINTS=host1:8084,host2:8084 -e PRELOAD_OBJ=500 -e LOCATION=load-1-4 scenarios/preset/preset_s3.js
```
  * `S3_ENDPOINTS` - S3 gateway addresses (`host:port` or `http(s)://host:port`). Comma-separated list spreads bucket creates and object puts across gateways.
  * `BUCKETS` - number of buckets to create (ignored when `UPDATE=true`).
  * `LOCATION` - container policy name (from `policy.json`). Re-run `aws configure` if the policy file changes.
  * `VERSIONING` - `true`/`false` (default: `false`). Enables bucket versioning when `true`.
  * `NO_VERIFY_SSL` - `true`/`false` (default: `true`). Skips TLS certificate verification when `true`.
  * `S3_TIMEOUT` - HTTP client request timeout duration (default: `120s`).

3. Execute scenario with options:

```shell
$ ./k6 run -e DURATION=60 -e WRITE_OBJ_SIZE=8192 -e READERS=20 -e WRITERS=20 -e DELETERS=30 -e DELETE_AGE=10 -e S3_ENDPOINTS=host1:8084,host2:8084 -e PREGEN_JSON=s3.json scenarios/s3.js
```

Options (in addition to the common options):
  * `S3_ENDPOINTS` - endpoints of S3 gateways in format `host:port`. To specify multiple endpoints separate them by comma.
  * `ENDPOINT_SELECTION` - endpoint selection algorithm. Possible values: `random` (default) picks an endpoint for each request, `round-robin` assigns one endpoint per VU; any other value is an error.
  * `BUCKET_SELECTION` - bucket selection algorithm for VU's object write and read operations. Possible values: `random` (default), `round-robin`; any other value is an error.
  * `LISTERS` - number of VUs performing list operations.
  * `SLEEP_LIST` - time interval (in seconds) between listing VU iterations.
  * `LIST_PREFIX` - prefix to list. The default is empty, which lists the whole bucket. One LIST iteration follows all pages, so its duration grows with the number of objects.
  * `DELETERS` - number of VUs performing delete operations (using deleters requires that options `DELETE_AGE` and `REGISTRY_FILE` are specified as well).
  * `DELETE_AGE` - age of object in seconds before which it can not be deleted. This parameter can be used to control how many objects we have in the system under load.
  * `SLEEP_DELETE` - time interval (in seconds) between deleting VU iterations.
  * `OBJ_NAME` - if specified, this name will be used for all write operations instead of random generation.

## Verify

This scenario allows to verify that objects created by a previous run are really stored in the system and their data is not corrupted. Running this scenario assumes that you've already run gRPC or HTTP or S3 scenario with option `REGISTRY_FILE`.

To verify stored objects execute scenario with options:

```
./k6 run -e CLIENTS=200 -e TIME_LIMIT=120 -e GRPC_ENDPOINTS=host1:8080,host2:8080 -e S3_ENDPOINTS=host1:8084,host2:8084 -e REGISTRY_FILE=registry.bolt scenarios/verify.js
```

Scenario picks up all objects in `created` status. If object is stored correctly, its' status will be changed into `verified`. If object does not exist or its' data is corrupted, then the status will be changed into `invalid`.
Scenario ends as soon as all objects are checked or time limit is exceeded.

Running `VERIFY` scenario modifies status of objects in `REGISTRY_FILE`. Objects that have been verified once won't be verified again. If you would like to verify the same set of objects multiple times, you can create a copy of `REGISTRY_FILE` produced by the `LOAD` scenario and run `VERIFY` against the copy of the file.

Objects produced by HTTP scenario will be verified via gRPC endpoints.

Options:
  * `CLIENTS` - number of VUs for verifying objects (VU can handle both GRPC and S3 objects)
  * `TIME_LIMIT` - amount of time in seconds that is sufficient to verify all objects. If this time interval ends, then verification process will be interrupted and objects that have not been checked will stay in the `created` state.
  * `REGISTRY_FILE` - database file from which objects for verification should be read.
  * `SLEEP` - time interval (in seconds) between VU iterations.
  * `SELECTION_SIZE` - size of batch to select for deletion (default: 1000).
  * `DIAL_TIMEOUT` - timeout to connect to a node, which includes opening the session (in seconds).
  * `STREAM_TIMEOUT` - timeout for a single stream message for `PUT`/`GET` operations, and for a `HEAD`, a `DELETE` and every page of a `LIST` (in seconds).

## Verify preset 

Check what all preset objects is in cluster and can be got:
```
python ./scenarios/preset/check_objects_in_preset.py --endpoint az:8080 --preset_file ./scenarios/presets/grpc_1Mb_c1_o100.json 
```

Options: 
  * `--endpoint` - endpoint to get objects
  * `--preset_file` - path to preset file

Check what all objects in preset is compliance with container policy and get distribution of keys:
```
python ./scenarios/preset/check_policy_compliance.py --endpoints "az:8080,buky:8080,vedi:8080,glagoli:8080" --expected_copies 2 --preset_file "./scenarios/presets/grpc_10Mb_c100_o400.json"  
```

Options:
  * `--endpoints` - list of all live endpoints in cluster (comma separated)
  * `--preset_file` - path to preset file
  * `--expected_copies` - amount of expected copies for each object
  * `--max_workers` - amount of workers for check in parallel
  * `--print_failed` - print failed objects to console
