#!/usr/bin/env node

const { spawn } = require('node:child_process');
const path = require('node:path');

const targets = {
  'darwin-arm64': 'nodus-desktop-darwin-arm64',
  'darwin-x64': 'nodus-desktop-darwin-amd64',
  'linux-arm64': 'nodus-desktop-linux-arm64',
  'linux-x64': 'nodus-desktop-linux-amd64',
  'win32-x64': 'nodus-desktop-windows-amd64.exe',
};

const target = targets[`${process.platform}-${process.arch}`];
if (!target) {
  console.error(`Unsupported platform: ${process.platform}-${process.arch}`);
  process.exit(1);
}

const child = spawn(path.join(__dirname, 'bin', target), process.argv.slice(2), {
  stdio: 'inherit',
  windowsHide: false,
});

child.on('error', (error) => {
  console.error(error.message);
  process.exit(1);
});

child.on('exit', (code, signal) => {
  if (signal) process.kill(process.pid, signal);
  else process.exit(code ?? 1);
});
