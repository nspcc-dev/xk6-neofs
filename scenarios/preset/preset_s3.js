import datagen from 'k6/x/neofs/datagen';
import s3 from 'k6/x/neofs/s3';
import {
    MAX_RETRIES,
    RETRY_DELAY_SECONDS,
    buildPresetOptions,
    createPresetRunner,
    parseBool,
    parseCommonConfig,
    parseEndpoints,
    retryWithRotation,
    setupPreset,
    teardownPreset,
    uuidv4,
} from './common.js';

function normalizeS3Endpoint(endpoint) {
    if (endpoint.startsWith('http://') || endpoint.startsWith('https://')) {
        return endpoint;
    }
    return `http://${endpoint}`;
}

const cfg = parseCommonConfig('BUCKETS', 's3');
const endpoints = parseEndpoints(__ENV.S3_ENDPOINTS, 'S3_ENDPOINTS').map(normalizeS3Endpoint);
const location = __ENV.LOCATION || '';
const versioning = parseBool(__ENV.VERSIONING, 'VERSIONING', false);
const noVerifySSL = parseBool(__ENV.NO_VERIFY_SSL, 'NO_VERIFY_SSL', true);
const timeout = __ENV.S3_TIMEOUT || '120s';

const clientParams = {
    no_verify_ssl: String(noVerifySSL),
    timeout,
};

const generator = datagen.generator(1024 * cfg.size);
const clients = new Array(endpoints.length);

function getClient(idx) {
    if (!clients[idx]) {
        clients[idx] = s3.connect(endpoints[idx], clientParams);
    }
    return clients[idx];
}

function isAlreadyOwnedError(errMsg) {
    return (
        errMsg.includes('BucketAlreadyOwnedByYou') ||
        errMsg.includes('BucketAlreadyExists') ||
        errMsg.includes('succeeded and you already own it')
    );
}

function createBucket(iter) {
    const bucketName = uuidv4();
    const client = getClient(iter % endpoints.length);
    const params = location ? { location_constraint: location } : {};

    const resp = client.createBucket(bucketName, params);
    if (!resp.success && !isAlreadyOwnedError(resp.error || '')) {
        console.error(`Bucket ${bucketName} has not been created: ${resp.error}`);
        return null;
    }

    if (versioning) {
        const vResp = client.putBucketVersioning(bucketName, 'Enabled');
        if (!vResp.success) {
            console.error(`Bucket versioning has not been applied for bucket ${bucketName}: ${vResp.error}`);
        }
    }

    return bucketName;
}

function uploadObject(bucket, uploadIdx) {
    const key = uuidv4();
    const { payload } = generator.genPayload(false);

    const uploaded = retryWithRotation(endpoints, uploadIdx, (idx, attempt) => {
        const retrySuffix = attempt + 1 < MAX_RETRIES ? `, retrying after ${RETRY_DELAY_SECONDS}s...` : '';
        try {
            const resp = getClient(idx).put(bucket, key, payload);
            if (resp.success) {
                return key;
            }
            console.error(
                `Object ${key} has not been uploaded to ${endpoints[idx]} (${attempt + 1}/${MAX_RETRIES}): ${resp.error}${retrySuffix}`,
            );
        } catch (err) {
            console.error(
                `Object ${key} has not been uploaded to ${endpoints[idx]} (${attempt + 1}/${MAX_RETRIES}): ${err}${retrySuffix}`,
            );
        }
        return null;
    });

    if (!uploaded) {
        console.error(`Object ${key} has not been uploaded after ${MAX_RETRIES} tries.`);
    }
    return uploaded;
}

export const options = buildPresetOptions(cfg);

export function setup() {
    return setupPreset(cfg, 'buckets', endpoints);
}

export default createPresetRunner(cfg, {
    createTarget: createBucket,
    uploadObject,
});

export function teardown(data) {
    teardownPreset(cfg, 's3', 'buckets', data);
}
