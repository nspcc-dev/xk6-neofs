import crypto from 'k6/crypto';
import exec from 'k6/execution';
import { sleep } from 'k6';
import preset from 'k6/x/neofs/preset';

export const MAX_RETRIES = 5;
export const RETRY_DELAY_SECONDS = 1;

export function uuidv4() {
    const bytes = new Uint8Array(crypto.randomBytes(16));
    bytes[6] = (bytes[6] & 0x0f) | 0x40;
    bytes[8] = (bytes[8] & 0x3f) | 0x80;

    let hex = '';
    for (let i = 0; i < bytes.length; i++) {
        hex += bytes[i].toString(16).padStart(2, '0');
    }
    return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}

export function parseEndpoints(raw, envName) {
    if (!raw) {
        throw new Error(`${envName} is required`);
    }
    const endpoints = raw
        .split(',')
        .map((e) => e.trim())
        .filter((e) => e.length > 0);
    if (endpoints.length === 0) {
        throw new Error(`${envName} must contain at least one endpoint`);
    }
    return endpoints;
}

export function parseNonNegInt(raw, envName, defaultVal) {
    if (raw === undefined || raw === '') {
        if (defaultVal !== undefined) {
            return defaultVal;
        }
        throw new Error(`${envName} is required`);
    }
    const trimmed = String(raw).trim();
    if (!/^\d+$/.test(trimmed)) {
        throw new Error(`invalid ${envName} '${raw}', expected a non-negative integer`);
    }
    return parseInt(trimmed, 10);
}

export function parsePosInt(raw, envName, defaultVal) {
    const val = parseNonNegInt(raw, envName, defaultVal);
    if (val <= 0) {
        throw new Error(`invalid ${envName} '${raw}', expected a positive integer`);
    }
    return val;
}

export function parseBool(raw, envName, defaultVal = false) {
    if (raw === undefined || raw === '') {
        return defaultVal;
    }
    const lower = String(raw).trim().toLowerCase();
    if (lower === 'true' || lower === '1') {
        return true;
    }
    if (lower === 'false' || lower === '0') {
        return false;
    }
    throw new Error(`invalid ${envName} '${raw}', expected 'true' or 'false'`);
}

export function requireString(raw, envName) {
    if (!raw || !String(raw).trim()) {
        throw new Error(`${envName} is required`);
    }
    return String(raw).trim();
}

export function parseCommonConfig(targetEnvName, kind) {
    const size = parseNonNegInt(__ENV.SIZE, 'SIZE');
    const preloadObj = parseNonNegInt(__ENV.PRELOAD_OBJ, 'PRELOAD_OBJ');
    const out = requireString(__ENV.OUT, 'OUT');
    const workers = parsePosInt(__ENV.WORKERS, 'WORKERS', 50);
    const update = parseBool(__ENV.UPDATE, 'UPDATE', false);
    const maxDuration = __ENV.MAX_DURATION || '24h';

    let existingTargets = null;
    let createCount = 0;
    let targetCount = 0;

    if (update) {
        existingTargets = preset.loadTargets(out, kind);
        if (existingTargets.length === 0) {
            throw new Error(`no existing targets found in ${out}`);
        }
        targetCount = existingTargets.length;
    } else {
        targetCount = parsePosInt(__ENV[targetEnvName], targetEnvName);
        createCount = targetCount;
    }

    const uploadCount = targetCount * preloadObj;
    const totalIterations = createCount + uploadCount;

    return {
        size,
        preloadObj,
        out,
        workers,
        update,
        maxDuration,
        createCount,
        targetCount,
        uploadCount,
        totalIterations,
        existingTargets,
    };
}

export function buildPresetOptions(cfg) {
    const iterations = Math.max(1, cfg.totalIterations);
    const vus = Math.max(1, Math.min(cfg.workers, iterations));
    return {
        scenarios: {
            preset: {
                executor: 'shared-iterations',
                vus,
                iterations,
                maxDuration: cfg.maxDuration,
            },
        },
        summaryTrendStats: ['avg', 'min', 'med', 'max', 'p(90)', 'p(95)', 'p(99)'],
    };
}

export function retryWithRotation(endpoints, startIndex, fn) {
    for (let attempt = 0; attempt < MAX_RETRIES; attempt++) {
        const idx = (startIndex + attempt) % endpoints.length;
        const res = fn(idx, attempt);
        if (res !== null && res !== undefined) {
            return res;
        }
        if (attempt + 1 < MAX_RETRIES) {
            sleep(RETRY_DELAY_SECONDS);
        }
    }
    return null;
}

export function createPresetRunner(cfg, { createTarget, uploadObject }) {
    let cachedTargets = null;

    return function runIteration() {
        const iter = exec.scenario.iterationInTest;
        if (iter >= cfg.totalIterations) {
            return;
        }

        if (iter < cfg.createCount) {
            try {
                const id = createTarget(iter);
                if (id) {
                    preset.addTarget(id);
                }
            } finally {
                preset.targetDone();
            }
            return;
        }

        if (cachedTargets === null) {
            preset.waitTargets();
            cachedTargets = preset.targets();
        }

        const uploadIdx = iter - cfg.createCount;
        const targetIdx = Math.floor(uploadIdx / cfg.preloadObj);
        if (targetIdx >= cachedTargets.length) {
            return;
        }

        const target = cachedTargets[targetIdx];
        const objectID = uploadObject(target, uploadIdx);
        if (objectID) {
            preset.addObject(target, objectID);
        }
    };
}

export function setupPreset(cfg, label, endpoints) {
    if (cfg.update) {
        preset.setTargets(cfg.existingTargets);
    } else {
        preset.initTargets(cfg.createCount);
    }

    console.log(`Endpoints: ${endpoints.join(', ')}`);
    if (cfg.update) {
        console.log(`Using ${cfg.targetCount} existing ${label} from ${cfg.out}`);
    } else {
        console.log(`Creating ${cfg.createCount} ${label}`);
    }
    console.log(`Preloading ${cfg.preloadObj} objects (${cfg.size} Kb) per target`);

    return { startTime: Date.now() };
}

export function teardownPreset(cfg, kind, label, data) {
    const res = preset.save(cfg.out, kind, cfg.size);
    const elapsedSec = data && data.startTime ? (Date.now() - data.startTime) / 1000 : 0;
    const rate = elapsedSec > 0 ? Math.round(res.objects / elapsedSec) : 0;
    console.log(
        `Saved ${cfg.out}: ${res.targets} ${label}, ${res.objects} objects in ${elapsedSec.toFixed(1)}s (${rate} obj/s)`,
    );
}
