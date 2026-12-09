import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {normalizeVersionTag, targetName, verifyChecksum} from './bootstrap.mjs';

test('targetName maps supported platforms and rejects unsupported ones', () => {
  assert.equal(targetName('linux', 'x64'), 'artifact-store-linux-amd64');
  assert.equal(targetName('linux', 'arm64'), 'artifact-store-linux-arm64');
  assert.equal(targetName('darwin', 'arm64'), 'artifact-store-darwin-arm64');
  assert.equal(targetName('win32', 'x64'), 'artifact-store-windows-amd64.exe');
  assert.throws(() => targetName('freebsd', 'x64'), /unsupported platform/);
});

test('normalizeVersionTag handles release-please plain or v-prefixed versions', () => {
  assert.equal(normalizeVersionTag('1.2.3\n'), 'v1.2.3');
  assert.equal(normalizeVersionTag('v1.2.3\n'), 'v1.2.3');
});

test('verifyChecksum accepts matching digest and rejects tamper or missing entry', () => {
  const payload = Buffer.from('fake-binary-bytes');
  const digest = createHash('sha256').update(payload).digest('hex');
  const checksums = `${digest}  artifact-store-linux-amd64\n`;

  assert.equal(verifyChecksum('artifact-store-linux-amd64', payload, checksums), digest);
  assert.throws(
    () => verifyChecksum('artifact-store-linux-amd64', Buffer.from('tampered'), checksums),
    /checksum mismatch/,
  );
  assert.throws(
    () => verifyChecksum('artifact-store-darwin-arm64', payload, checksums),
    /not found/,
  );
});
