// Offline Play listing kit. Rasterise authored SVG with the original 9:16 app
// captures as linked assets. The source images are never rewritten: the enlarged
// detail on a card is a crop of a real capture, never redrawn interface.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { basename, dirname, join, resolve } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const fonts = resolve(here, '../../../app/src/main/res/font')
const { feature, phone, tablet } = JSON.parse(readFileSync(join(here, 'play-pt-BR.json')))
const brand = resolve(here, '../../../landing/static/assets/brand/abastevo-logo.svg')
const photo = join(here, 'abastevo-station-dusk.png')
const esc = value => value.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;')
const url = file => esc(pathToFileURL(file).href)
const type = (x, y, size, color, label, tracking = '-0.045em') =>
  `<text x="${x}" y="${y}" fill="${color}" font-family="Manrope ExtraLight" font-weight="800" font-size="${size}" letter-spacing="${tracking}">${esc(label)}</text>`
const logo = (x, y, size) => `<image xlink:href="${url(brand)}" x="${x}" y="${y}" width="${size}" height="${size}"/>`

function validateText (item) {
  assert.equal(item.headline.length, 2)
  assert.ok(item.alt.length > 10 && item.alt.length <= 140)
  assert.doesNotMatch(item.headline.join(' '), /(grátis|gratuito|desconto|R\$|#1|instale|baixe|assine|melhor|teste agora)/i)
}

function checkPNG (file, width, height) {
  const png = readFileSync(file)
  assert.equal(png.subarray(0, 8).toString('hex'), '89504e470d0a1a0a', file)
  assert.equal(png.readUInt32BE(16), width, file)
  assert.equal(png.readUInt32BE(20), height, file)
  assert.equal(png[24], 8, file)
  assert.equal(png[25], 2, file) // RGB, no alpha
  assert.ok(png.length < 8_000_000, file)
  return createHash('sha256').update(png).digest('hex')
}

const handset = { width: 1080, height: 1920 }
// Every set is drawn on the same 1080 x 1920 canvas; only the capture differs.
const tablets = {
  '7in': { width: 1080, height: 1920 },
  '10in': { width: 1440, height: 2560 }
}

function authenticCapture (shot, device, sha256) {
  const path = resolve(here, shot)
  const digest = checkPNG(path, device.width, device.height)
  if (sha256) assert.equal(digest, sha256, shot)
  return url(path)
}

const backgrounds = join(here, 'abastevo-backdrops.png')
// Cells of the 3 x 2 contact sheet; `mirror` flips a cell that appears twice.
const scenes = {
  skyline: { cell: 0 },
  station: { cell: 1 },
  road: { cell: 2 },
  nozzle: { cell: 3 },
  gauge: { cell: 4 },
  vehicles: { cell: 5 },
  charge: { cell: 1, mirror: true },
  dusk: { photo: true }
}
const accent = '#83F6BB'
// Widest headline line that fits, for Manrope ExtraBold at -0.045em.
const fit = lines => Math.min(128, Math.floor(1700 / Math.max(...lines.map(line => line.length))))

function backdrop (scene) {
  const { cell, mirror, photo: dusk } = scenes[scene]
  if (dusk) return `<image xlink:href="${url(photo)}" x="-420" y="0" width="1520" height="742" preserveAspectRatio="xMidYMid slice"/>`
  // Inset the frame to leave a few pixels of bleed at each edge.
  const x = -10 - (cell % 3) * 1100
  const y = -8 - Math.floor(cell / 3) * 750.5
  const image = `<image xlink:href="${url(backgrounds)}" x="${x}" y="${y}" width="3300" height="1501"/>`
  return mirror ? `<g transform="translate(1080 0) scale(-1 1)"><clipPath id="cell"><rect width="1080" height="728"/></clipPath><g clip-path="url(#cell)">${image}</g></g>` : image
}

// The detail that carries the benefit, enlarged over the screen it comes from.
function focusCard (item, device) {
  if (!item.focus) return ''
  const { crop: [x, y, w, h], at: [left, top], width } = item.focus
  const href = authenticCapture(item.focus.source ?? item.shot, device)
  const scale = width / w
  const height = h * scale
  return `
    <rect x="${left}" y="${top + 26}" width="${width}" height="${height}" rx="46" fill="#000" opacity=".6" filter="url(#lift)"/>
    <clipPath id="focus"><rect x="${left}" y="${top}" width="${width}" height="${height}" rx="46"/></clipPath>
    <g clip-path="url(#focus)"><image xlink:href="${href}" x="${left - x * scale}" y="${top - y * scale}" width="${device.width * scale}" height="${device.height * scale}"/></g>
    <rect x="${left}" y="${top}" width="${width}" height="${height}" rx="46" fill="none" stroke="${accent}" stroke-width="7"/>`
}

function screenScene (item, device) {
  const size = fit(item.headline)
  const href = authenticCapture(item.shot, device, item.sha256)
  // The tablet clock sits closer to the edge, so a tighter corner keeps it whole.
  const corner = device === handset ? 67 : 36
  return `
    <defs>
      <clipPath id="background"><rect width="1080" height="728"/></clipPath>
      <linearGradient id="shade" x1="0" x2="1">
        <stop stop-color="#040909" stop-opacity=".93"/>
        <stop offset=".48" stop-color="#040909" stop-opacity=".55"/>
        <stop offset="1" stop-color="#020705" stop-opacity=".05"/>
      </linearGradient>
      <linearGradient id="fade" x1="0" x2="0" y1="0" y2="1">
        <stop stop-color="#080F0E" stop-opacity=".23"/>
        <stop offset=".45" stop-color="#080F0E" stop-opacity="0"/>
        <stop offset="1" stop-color="#080F0E"/>
      </linearGradient>
      <filter id="lift" x="-10%" y="-30%" width="120%" height="180%"><feGaussianBlur stdDeviation="26"/></filter>
    </defs>
    <rect width="1080" height="1920" fill="#080F0E"/>
    <g clip-path="url(#background)">
      ${backdrop(item.scene)}
      <rect width="1080" height="728" fill="url(#shade)"/>
      <rect width="1080" height="728" fill="url(#fade)"/>
    </g>
    <rect x="76" y="83" width="45" height="8" rx="4" fill="${accent}"/>
    ${type(142, 98, 33, accent, item.tag, '0.09em')}
    ${type(66, 250, size, '#FFFFFF', item.headline[0])}
    ${type(66, 250 + size * 1.06, size, accent, item.headline[1])}
    <clipPath id="screen"><rect x="92" y="538" width="896" height="1592.89" rx="${corner}"/></clipPath>
    <image xlink:href="${href}" x="92" y="538" width="896" height="1592.89" clip-path="url(#screen)"/>
    <rect x="92" y="538" width="896" height="1592.89" rx="${corner}" fill="none" stroke="#fff" stroke-opacity=".28" stroke-width="3"/>
    ${focusCard(item, device)}`
}

function cover (item) {
  return `
    <image xlink:href="${url(photo)}" width="1024" height="500" preserveAspectRatio="xMidYMid slice"/>
    ${logo(68, 100, 58)}
    ${type(131, 141, 34, '#ffffff', 'Abastevo')}
    ${type(76, 247, 68, '#ffffff', item.headline[0])}
    ${type(76, 321, 68, '#83F6BB', item.headline[1])}`
}

function build (out, work) {
  const config = join(work, 'fonts.conf')
  writeFileSync(config, `<fontconfig><dir>${esc(fonts)}</dir><cachedir>${esc(work)}</cachedir></fontconfig>`)
  const env = { ...process.env, FONTCONFIG_FILE: config, HOME: work, XDG_CACHE_HOME: work, XDG_CONFIG_HOME: work, SOURCE_DATE_EPOCH: '0' }
  const font = execFileSync('fc-match', ['--format=%{file}', 'Manrope ExtraLight:weight=205'], { env, encoding: 'utf8' })
  assert.equal(basename(font), 'manrope_extrabold.ttf')

  const files = []
  function render (file, width, height, content, item, canvas = { width, height }) {
    const path = join(out, file)
    const page = join(work, basename(file) + '.svg')
    writeFileSync(page, `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"
      width="${width}" height="${height}" viewBox="0 0 ${canvas.width} ${canvas.height}">${content}</svg>`)
    execFileSync('inkscape', [page, '--export-type=png', '--export-png-color-mode=RGB_8', '--export-filename=' + path], { env })
    const sha256 = checkPNG(path, width, height)
    if (item) files.push({ file, width, height, alt: item.alt, source: item.shot, sha256 })
    console.log(file, width, height, sha256)
  }

  assert.equal(phone.length, 8)
  assert.equal(new Set(phone.map(item => item.shot)).size, phone.length)
  phone.forEach(item => assert.ok(scenes[item.scene] && item.tag && item.sha256, item.name))
  assert.equal(tablet.length, 6)
  const sets = Object.entries(tablets).map(([name, device]) => ({
    name, device, cards: tablet.map(({ sizes, ...copy }) => ({ ...copy, ...sizes[name] }))
  }))
  sets.forEach(({ cards }) => {
    assert.equal(new Set(cards.map(item => item.shot)).size, cards.length)
    cards.forEach(item => assert.ok(scenes[item.scene] && item.tag && item.sha256, item.name))
  })
  ;[feature, ...phone, ...tablet].forEach(validateText)
  mkdirSync(join(out, 'phone'), { recursive: true })
  render('feature-graphic-1024x500.png', 1024, 500,
    cover(feature), feature)
  phone.forEach((item, index) => render(`phone/0${index + 1}-${item.name}.png`, 1080, 1920, screenScene(item, handset), item))
  const thumbnails = files.slice(1, 1 + phone.length).map(({ file }, i) =>
    `<image xlink:href="${url(join(out, file))}" x="${18 + i * 240}" y="552" width="225" height="400"/>`)
  render('preview.png', 1940, 972, `<rect width="1940" height="972" fill="#e6e7e1"/>
    <image xlink:href="${url(join(out, files[0].file))}" x="458" y="24" width="1024" height="500"/>${thumbnails.join('')}`)
  sets.forEach(({ name, device: { width, height }, cards }) => {
    mkdirSync(join(out, `tablet-${name}`), { recursive: true })
    cards.forEach((item, index) =>
      render(`tablet-${name}/0${index + 1}-${item.name}.png`, width, height, screenScene(item, { width, height }), item, handset))
  })
  const shelf = files.slice(1 + phone.length).map(({ file }, i) =>
    `<image xlink:href="${url(join(out, file))}" x="${18 + (i % tablet.length) * 319}" y="${18 + Math.floor(i / tablet.length) * 557}" width="304" height="540"/>`)
  render('preview-tablet.png', 1930, 1133, `<rect width="1930" height="1133" fill="#e6e7e1"/>${shelf.join('')}`)
  writeFileSync(join(out, 'pt-BR.json'), JSON.stringify(files, null, 2) + '\n')
}

if (process.argv.length !== 3) throw new Error('Usage: node build_play_kit.mjs OUTPUT_DIRECTORY')
const work = mkdtempSync(join(tmpdir(), 'abastevo-art-'))
try {
  build(resolve(process.argv[2]), work)
} finally {
  rmSync(work, { recursive: true, force: true })
}
