#!/usr/bin/env node
'use strict';

// The tarball carries each native executable. No install script or network fetch.
const { spawnSync } = require('node:child_process');
const path = require('node:path');
const { existsSync } = require('node:fs');

const os = { win32: 'windows', darwin: 'darwin', linux: 'linux' }[process.platform];
const arch = { x64: 'amd64', arm64: 'arm64' }[process.arch];
if (!os || !arch) {
  console.error('jankdiff: unsupported platform ' + process.platform + '/' + process.arch);
  process.exit(2);
}
const name = 'jankdiff-' + os + '-' + arch + (os === 'windows' ? '.exe' : '');
const executable = path.join(__dirname, 'native', name);
if (!existsSync(executable)) {
  console.error('jankdiff: missing packaged binary. Use the release tarball or run python scripts/release.py --npm.');
  process.exit(2);
}
const result = spawnSync(executable, process.argv.slice(2), { stdio: 'inherit', shell: false });
if (result.error) console.error('jankdiff: ' + result.error.message);
process.exitCode = result.status ?? 2;
