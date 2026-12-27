// Test data for the calendar of short articles and glossary terms. The files in
// content/leituras change as people approve, move or correct a text, so tests
// that need a given stage of that calendar build it from a copy.
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { publicationDay } from '../../scripts/content/readings.mjs';

const directory = path.resolve(import.meta.dirname, '../../content/leituras');
const names = ['artigos', 'glossario'];
const read = (dir, name) => JSON.parse(fs.readFileSync(path.join(dir, name + '.json'), 'utf8'));

export function readingFixture(t) {
  const base = fs.mkdtempSync(path.join(os.tmpdir(), 'readings-'));
  t.after(() => fs.rmSync(base, { recursive: true, force: true }));
  const readingsDir = path.join(base, 'content');
  fs.cpSync(directory, readingsDir, { recursive: true });
  const [articles, glossary] = names.map((name) => read(readingsDir, name));
  const items = [...articles, ...glossary];
  const dates = articles.map((item) => item.datePublished).sort();
  articles.forEach((item, index) => { item.datePublished = dates[index]; });
  glossary[0].datePublished = dates[0];
  for (const item of items) {
    item.humanReviewedOn = null;
    delete item.correctedOn;
    if (item.checkedOn > item.datePublished) item.checkedOn = item.datePublished;
  }
  const save = () => {
    fs.writeFileSync(path.join(readingsDir, 'artigos.json'), JSON.stringify(articles));
    fs.writeFileSync(path.join(readingsDir, 'glossario.json'), JSON.stringify(glossary));
  };
  const publish = (chosen = items) => {
    for (const item of chosen) item.humanReviewedOn = item.datePublished;
    save();
  };
  return { articles, glossary, save, publish, readingsDir, outDir: path.join(base, 'out') };
}

// The routes a build must add for these files on this day, index pages included.
export function dueReadings({ readingsDir, today }) {
  return names.flatMap((name) => {
    const due = read(readingsDir, name).filter((item) => item.humanReviewedOn && item.datePublished <= today
      && (item.slug !== 'historico-da-gasolina' || item.rightsEvidence));
    return due.length ? [`/${name}/`, ...due.map((item) => `/${name}/${item.slug}/`)] : [];
  });
}

export function readingStages(t) {
  const stage = (name, prepare) => {
    const data = readingFixture(t);
    const today = prepare(data);
    return { name, readingsDir: data.readingsDir, today };
  };
  return [
    { name: 'the committed files today', readingsDir: directory, today: publicationDay(new Date()) },
    stage('nothing approved on the first date', ({ articles, save }) => {
      save();
      return articles[0].datePublished;
    }),
    stage('only the first article approved and due', ({ articles, publish }) => {
      publish([articles[0]]);
      return articles[0].datePublished;
    }),
    stage('everything approved and due', ({ articles, publish }) => {
      articles.at(-1).rightsEvidence = 'https://www.gov.br/anp/review-fixture';
      publish();
      return '2099-01-01';
    }),
  ];
}
