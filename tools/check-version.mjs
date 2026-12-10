// Check that every build/release metadata file carries the VERSION value.
//
// Usage: node tools/check-version.mjs
//
// VERSION is the single source of truth. The installer reads it through
// /DAppVersion, the Go build injects it through -X main.Version, and
// docker-compose reads DCSMANAGER_VERSION. This script catches the copies that
// are not wired automatically.

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const read = (rel) => fs.readFileSync(path.join(root, rel), 'utf8');
const version = read('VERSION').trim();

const failures = [];
function expect(label, actual) {
  if (actual !== version) failures.push(`${label}: ${actual} != ${version}`);
}

if (!/^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/.test(version)) {
  failures.push(`VERSION is not a semantic version: ${version}`);
}

const pkg = JSON.parse(read('frontend/package.json'));
expect('frontend/package.json', pkg.version);

const lock = JSON.parse(read('frontend/package-lock.json'));
expect('frontend/package-lock.json', lock.version);
if (lock.packages?.['']?.version !== undefined) {
  expect('frontend/package-lock.json packages[""]', lock.packages[''].version);
}

const iss = read('installer/DCSManager.iss');
const issVersion = iss.match(/#define AppVersion "([^"]+)"/)?.[1];
if (!issVersion) failures.push('installer/DCSManager.iss: AppVersion fallback missing');
else expect('installer/DCSManager.iss', issVersion);

const env = read('.env.example');
const envVersion = env.match(/^DCSMANAGER_VERSION=(.+)$/m)?.[1]?.trim();
if (!envVersion) failures.push('.env.example: DCSMANAGER_VERSION missing');
else expect('.env.example', envVersion);

const compose = read('docker-compose.yml');
for (const match of compose.matchAll(/\$\{DCSMANAGER_VERSION:-([^}]+)\}/g)) {
  expect('docker-compose.yml default', match[1]);
}

// The Windows resource object is committed and is not rebuilt by go build. A
// stale .syso silently gives the exe the previous FileVersion in Explorer.
const sysoPath = path.join(root, 'backend/cmd/dcsmanager/rsrc_windows_amd64.syso');
if (fs.existsSync(sysoPath)) {
  const syso = fs.readFileSync(sysoPath);
  if (!syso.includes(Buffer.from(version, 'utf16le'))) {
    failures.push('backend/cmd/dcsmanager/rsrc_windows_amd64.syso: version mismatch (run build.ps1 -Target winres)');
  }
} else {
  failures.push('backend/cmd/dcsmanager/rsrc_windows_amd64.syso: missing');
}

if (failures.length) {
  console.error('Version metadata is inconsistent:');
  for (const failure of failures) console.error(`  ${failure}`);
  process.exit(1);
}
console.log(`Version metadata OK: ${version}`);
