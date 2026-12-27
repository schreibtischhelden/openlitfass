// Copies example-instance/ and moves its events so that FIRST_DAY of the
// example data falls on E2E_DATE. The site is built with the real clock
// (static pages and the embed page leave out past events), so the dates have
// to move with it; the tests then fix the browser clock on E2E_DATE.
//
//   E2E_DATE=2026-12-23 node prepare-instance.js <output directory>
import { cpSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

// The second day of the example data: it has two events in two categories,
// and one earlier event that must not be listed any more.
const FIRST_DAY = '2026-11-21';
const DAY_MS = 24 * 60 * 60 * 1000;

const [out] = process.argv.slice(2);
const date = process.env.E2E_DATE;
if (!out || !/^\d{4}-\d{2}-\d{2}$/.test(date ?? '')) {
  console.error('usage: E2E_DATE=YYYY-MM-DD node prepare-instance.js <output directory>');
  process.exit(2);
}

const shift = Date.parse(date) - Date.parse(FIRST_DAY);
const move = (day) => new Date(Date.parse(day) + shift).toISOString().slice(0, 10);

rmSync(out, { recursive: true, force: true });
cpSync(join(import.meta.dirname, '..', 'example-instance'), out, { recursive: true });

const file = join(out, 'data', 'events.json');
const data = JSON.parse(readFileSync(file, 'utf8'));
for (const event of data.events) event.date = move(event.date);
// Beyond the days that embed.html contains.
const festival = { ...data.events[0], id: 'sommerfest-e2e', title: 'Sommerfest im Park',
  date: new Date(Date.parse(date) + 100 * DAY_MS).toISOString().slice(0, 10) };
data.events.push(festival);
data.generatedAt = `${date}T05:00:00Z`;
writeFileSync(file, JSON.stringify(data, null, 2));

// Its texts in either language, as a source with "translations" has them; the
// site uses those of the language that is not that of the content.
for (const language of ['de', 'en']) {
  const events = { [festival.id]: { title: `Summer party (${language})` } };
  writeFileSync(join(out, 'data', `translations.${language}.json`), JSON.stringify({ format: 1, language, events }, null, 2));
}

// The example instance has no places; the tests need two types, with events,
// and a place of which little is known.
const square = ['M4 4h16v16h-16z'];
const places = {
  types: [{ name: 'Platz', icon: square }, { name: 'Garten', icon: square }],
  places: [
    { id: 'marktplatz', name: 'Marktplatz', type: 'Platz', address: 'Musterstraße 40, 99999 Musterstadt', hours: '10:00-18:00' },
    { id: 'alte-linde', name: 'Alte Linde', type: 'Platz', lat: 51.17, lon: 10.52 },
    { id: 'gemeinschaftsgarten', name: 'Gemeinschaftsgarten', type: 'Garten', address: 'Musterstraße 30, 99999 Musterstadt', hours: 'off', features: ['family'] },
  ],
};
writeFileSync(join(out, 'places.json'), JSON.stringify(places, null, 2));
// As fetch writes them for addresses that it found in the address index.
writeFileSync(join(out, 'data', 'place-coordinates.json'), JSON.stringify({
  marktplatz: { address: 'Musterstraße 40, 99999 Musterstadt', lat: 51.16, lon: 10.45 },
}));

// Categories without events of their own: two of a group and two rare ones,
// which leave more than the panel keeps in sight.
const categoriesFile = join(out, 'data', 'categories.json');
const categories = JSON.parse(readFileSync(categoriesFile, 'utf8'));
categories.categories.push(
  { name: 'Theater', icon: square, group: 'Kultur' },
  { name: 'Musik', icon: square, group: 'Kultur' },
  { name: 'Beratung', icon: square },
  { name: 'Spielen', icon: square },
);
writeFileSync(categoriesFile, JSON.stringify(categories, null, 2));

// A page of the instance itself, as existing instances have them.
writeFileSync(join(out, 'site', 'hinweis.html'),
  '<!DOCTYPE html><html lang="de"><title>Hinweis</title><p style="color:rgb(1, 2, 3)">Hinweis</p></html>\n');

// Under a path of a domain (path.spec.js).
if (process.env.E2E_BASE_URL) {
  const configFile = join(out, 'instance.json');
  const config = JSON.parse(readFileSync(configFile, 'utf8'));
  config.baseUrl = process.env.E2E_BASE_URL;
  writeFileSync(configFile, JSON.stringify(config, null, 2));
}

// Guards the tests against an example data set that no longer fits them.
if (!data.events.some((event) => event.date === date)) {
  console.error(`no example event on ${FIRST_DAY}: adjust FIRST_DAY and the specs`);
  process.exit(1);
}
