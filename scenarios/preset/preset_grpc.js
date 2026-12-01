import datagen from 'k6/x/neofs/datagen';
import native from 'k6/x/neofs/native';
import {
    MAX_RETRIES,
    RETRY_DELAY_SECONDS,
    buildPresetOptions,
    createPresetRunner,
    parseCommonConfig,
    parseEndpoints,
    parseNonNegInt,
    retryWithRotation,
    setupPreset,
    teardownPreset,
    uuidv4,
} from './common.js';

const DEFAULT_POLICY = 'REP 2 IN X CBF 2 SELECT 2 FROM * AS X';

const cfg = parseCommonConfig('CONTAINERS', 'grpc');
const endpoints = parseEndpoints(__ENV.GRPC_ENDPOINTS, 'GRPC_ENDPOINTS');
const policy = __ENV.POLICY || DEFAULT_POLICY;
const dialTimeout = parseNonNegInt(__ENV.DIAL_TIMEOUT, 'DIAL_TIMEOUT', 5);
const streamTimeout = parseNonNegInt(__ENV.STREAM_TIMEOUT, 'STREAM_TIMEOUT', 60);

const walletPath = __ENV.WALLET || '';
const rawPrivateKey = __ENV.PRIVATE_KEY || '';
if (walletPath && rawPrivateKey) {
    throw new Error('set either PRIVATE_KEY or WALLET, not both');
}

let privateKey = rawPrivateKey;
if (walletPath) {
    const walletParams = {};
    if (__ENV.WALLET_CONFIG) {
        walletParams.config = __ENV.WALLET_CONFIG;
    }
    if (__ENV.WALLET_PASSWORD) {
        walletParams.password = __ENV.WALLET_PASSWORD;
    }
    if (__ENV.WALLET_ADDRESS) {
        walletParams.address = __ENV.WALLET_ADDRESS;
    }
    privateKey = native.loadWalletKey(walletPath, walletParams);
}

const generator = datagen.generator(1024 * cfg.size);
const clients = new Array(endpoints.length);

function getClient(idx) {
    if (!clients[idx]) {
        clients[idx] = native.connect(endpoints[idx], privateKey, dialTimeout, streamTimeout);
    }
    return clients[idx];
}

function createContainer(iter) {
    const idx = iter % endpoints.length;
    let client;
    try {
        client = getClient(idx);
    } catch (err) {
        console.error(`Failed to connect to ${endpoints[idx]} for container creation: ${err}`);
        return null;
    }

    const resp = client.putContainer({
        acl: 'public-read-write',
        placement_policy: policy,
    });
    if (!resp.success) {
        console.error(`Container has not been created via ${endpoints[idx]}: ${resp.error}`);
        return null;
    }

    console.log(`Created container: ${resp.container_id}`);
    return resp.container_id;
}

function uploadObject(container, uploadIdx) {
    const { payload } = generator.genPayload(false);
    const headers = { FileName: uuidv4() };

    const objectID = retryWithRotation(endpoints, uploadIdx, (idx, attempt) => {
        const retrySuffix = attempt + 1 < MAX_RETRIES ? `, retrying after ${RETRY_DELAY_SECONDS}s...` : '';
        try {
            const resp = getClient(idx).put(container, headers, payload);
            if (resp.success) {
                return resp.object_id;
            }
            console.error(
                `Object has not been uploaded to ${container} via ${endpoints[idx]} (${attempt + 1}/${MAX_RETRIES}): ${resp.error}${retrySuffix}`,
            );
        } catch (err) {
            console.error(
                `Object has not been uploaded to ${container} via ${endpoints[idx]} (${attempt + 1}/${MAX_RETRIES}): ${err}${retrySuffix}`,
            );
        }
        return null;
    });

    if (!objectID) {
        console.error(`Object has not been uploaded to ${container} after ${MAX_RETRIES} tries.`);
    }
    return objectID;
}

export const options = buildPresetOptions(cfg);

export function setup() {
    if (!privateKey) {
        console.warn('Neither WALLET nor PRIVATE_KEY is set; generating a random key per client');
    }
    return setupPreset(cfg, 'containers', endpoints);
}

export default createPresetRunner(cfg, {
    createTarget: createContainer,
    uploadObject,
});

export function teardown(data) {
    teardownPreset(cfg, 'grpc', 'containers', data);
}
