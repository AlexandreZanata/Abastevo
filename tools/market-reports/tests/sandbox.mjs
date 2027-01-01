// Runs the library in a context that has the language, Intl and URL, and
// nothing else: node --experimental-vm-modules sandbox.mjs < {reply, options}
import fs from 'node:fs';
import path from 'node:path';
import vm from 'node:vm';

const root = path.resolve(import.meta.dirname, '..');
const context = vm.createContext({ URL });
/** @type {Map<string, vm.SourceTextModule>} */
const modules = new Map();

function load(file) {
  const inside = path.relative(root, file);
  if (inside !== 'report.mjs' && path.dirname(inside) !== 'lib') throw new Error(`The library imports ${inside}`);
  if (!modules.has(file)) modules.set(file, new vm.SourceTextModule(fs.readFileSync(file, 'utf8'), { context, identifier: inside }));
  return modules.get(file);
}

const entry = load(path.join(root, 'report.mjs'));
await entry.link((name, from) => {
  if (!name.startsWith('.')) throw new Error(`The library imports ${name}`);
  return load(path.resolve(root, path.dirname(from.identifier), name));
});
await entry.evaluate();
context.input = fs.readFileSync(0, 'utf8');
context.createReport = entry.namespace.createReport;
process.stdout.write(vm.runInContext('const { reply, options } = JSON.parse(input); JSON.stringify(createReport(reply, options))', context));
