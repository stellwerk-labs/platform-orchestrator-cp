import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { closeSync, constants, mkdtempSync, openSync, rmSync, writeSync } from 'node:fs';
import { join } from 'node:path';
import { text } from 'node:stream/consumers';
import test from 'node:test';
import { setTimeout as delay } from 'node:timers/promises';
import { fileURLToPath } from 'node:url';
import { lintCommits, parseCommits } from './lint-release-commits.mjs';

const sha = 'a'.repeat(40);
const encode = (message) => `${sha}\0${message}\0`;

test('parses complete multiline messages, not just titles', () => {
  const message = 'feat(modules)!: publish versions\n\nBREAKING CHANGE: immutable authoring.\n';
  assert.deepEqual(parseCommits(encode(message)), [{ sha, message }]);
});

test('rejects empty dispatch ranges and malformed input', () => {
  for (const input of ['', '\0', sha, `${sha}\0`, encode(''), `invalid\0feat: x\0`]) {
    assert.throws(() => parseCommits(input));
  }
});

test('valid wrapped breaking changes pass the actual repository rules', async () => {
  const results = await lintCommits(parseCommits(encode(
    'feat(modules)!: publish versions\n\nBREAKING CHANGE: immutable authoring.\nUse explicit promotion.',
  )));
  assert.equal(results[0].result.valid, true);
});

test('an earlier invalid footer fails even when the latest commit is valid', async () => {
  const bad = 'feat(modules)!: add versions\n\nBREAKING CHANGE: ' + 'x'.repeat(101);
  const results = await lintCommits(parseCommits(encode(bad) + encode('chore(release): prepare publication')));
  assert.equal(results[0].result.valid, false);
  assert.ok(results[0].result.errors.some(({ name }) => name === 'footer-max-line-length'));
  assert.equal(results[1].result.valid, true);
});

test('validates beyond the first API page of commits', async () => {
  const input = encode('fix(modules): retain history').repeat(101) + encode('invalid commit message');
  const results = await lintCommits(parseCommits(input));
  assert.equal(results.length, 102);
  assert.ok(results.slice(0, 101).every(({ result }) => result.valid));
  assert.equal(results[101].result.valid, false);
});

test('lints a complete record arriving on nonblocking stdin', { timeout: 5000 }, async (t) => {
  const directory = mkdtempSync('/dev/shm/commitlint-');
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  const fifo = join(directory, 'stdin');
  execFileSync('mkfifo', [fifo]);
  const inputFd = openSync(fifo, constants.O_RDONLY | constants.O_NONBLOCK);
  t.after(() => closeSync(inputFd));
  const writer = openSync(fifo, constants.O_WRONLY);

  const subject = 'fix: prüfe den Footer';
  const record = Buffer.from(encode(subject + '\n\nBREAKING CHANGE: ' + 'x'.repeat(101)));
  const split = record.indexOf(Buffer.from('ü')) + 1;
  const script = fileURLToPath(new URL('./lint-release-commits.mjs', import.meta.url));
  let output;
  try {
    writeSync(writer, record.subarray(0, split));
    const child = spawn(process.execPath, [script], { stdio: [inputFd, 'pipe', 'pipe'] });
    t.after(() => child.kill());
    output = Promise.all([once(child, 'close'), text(child.stdout), text(child.stderr)]);
    // Keep the FIFO open after the partial UTF-8 character has been read.
    await Promise.race([output, delay(250)]);
    writeSync(writer, record.subarray(split));
  } finally {
    closeSync(writer);
  }

  const [[code], report, errors] = await output;
  assert.equal(code, 1, errors);
  assert.match(report, /footer-max-line-length/, errors);
  assert.ok(report.includes(subject), report);
});
