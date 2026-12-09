import {execFileSync} from 'node:child_process';
import {createHash} from 'node:crypto';
import {chmodSync, existsSync, mkdirSync, writeFileSync} from 'node:fs';
import {join} from 'node:path';
import {VERSION} from './version.mjs';

const ACTION_REPO = process.env.ARTIFACT_STORE_ACTION_REPO || 'yourmoodai/artifact-store-action';

export function targetName(platform = process.platform, arch = process.arch) {
  const osMap = {linux: 'linux', darwin: 'darwin', win32: 'windows'};
  const archMap = {x64: 'amd64', arm64: 'arm64'};
  const goos = osMap[platform];
  const goarch = archMap[arch];
  if (!goos || !goarch) {
    throw new Error(`unsupported platform: ${platform}/${arch}`);
  }
  const ext = goos === 'windows' ? '.exe' : '';
  return `artifact-store-${goos}-${goarch}${ext}`;
}

export function normalizeVersionTag(raw) {
  const trimmed = raw.trim();
  return trimmed.startsWith('v') ? trimmed : `v${trimmed}`;
}

export function verifyChecksum(asset, binBuf, checksumsText) {
  const expectedLine = checksumsText
    .split(/\r?\n/)
    .find((line) => line.trim().endsWith(` ${asset}`) || line.trim().endsWith(` *${asset}`));
  if (!expectedLine) {
    throw new Error(`checksum entry for ${asset} not found in checksums.txt`);
  }
  const expectedSha = expectedLine.trim().split(/\s+/)[0].toLowerCase();
  const actualSha = createHash('sha256').update(binBuf).digest('hex');
  if (actualSha !== expectedSha) {
    throw new Error(`checksum mismatch for ${asset}: expected ${expectedSha}, got ${actualSha}`);
  }
  return actualSha;
}

async function fetchBuffer(url) {
  const res = await fetch(url, {redirect: 'follow'});
  if (!res.ok) {
    throw new Error(`failed to download ${url}: status ${res.status}`);
  }
  return Buffer.from(await res.arrayBuffer());
}

async function ensureBinary() {
  if (process.env.ARTIFACT_STORE_BIN) {
    return process.env.ARTIFACT_STORE_BIN;
  }

  const version = normalizeVersionTag(VERSION);
  const asset = targetName();
  const cacheBase = process.env.RUNNER_TOOL_CACHE || process.env.RUNNER_TEMP || '/tmp';
  const binDir = join(cacheBase, 'artifact-store', version);
  const binPath = join(binDir, asset);

  if (existsSync(binPath)) {
    return binPath;
  }

  mkdirSync(binDir, {recursive: true});
  const baseUrl = `https://github.com/${ACTION_REPO}/releases/download/${version}`;
  const [binBuf, checksumsBuf] = await Promise.all([
    fetchBuffer(`${baseUrl}/${asset}`),
    fetchBuffer(`${baseUrl}/checksums.txt`),
  ]);

  verifyChecksum(asset, binBuf, checksumsBuf.toString('utf8'));

  writeFileSync(binPath, binBuf);
  if (process.platform !== 'win32') {
    chmodSync(binPath, 0o755);
  }
  return binPath;
}

export async function run(subcommand) {
  const bin = await ensureBinary();
  execFileSync(bin, [subcommand], {stdio: 'inherit', env: process.env});
}
