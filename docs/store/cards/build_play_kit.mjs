// Offline Play listing kit. Rasterise authored SVG with the original 9:16
// tutorial PNGs as linked assets. The source images are never rewritten.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { basename, dirname, join, resolve } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const source = resolve(here, '../../assets/app-tutorial')
const fonts = resolve(here, '../../../app/src/main/res/font')
const entries = JSON.parse(readFileSync(join(source, 'manifest.json'))).features
const { feature, phone } = JSON.parse(readFileSync(join(here, 'play-pt-BR.json')))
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

function authenticCapture (shot) {
  const [id, name] = shot.split('/')
  const step = entries.find(f => f.id === id)?.steps.find(s => s.file === name)
  assert.ok(step && shot === id + '/' + name, shot)
  const path = join(source, shot)
  assert.equal(checkPNG(path, 1080, 1920), step.sha256, shot)
  return url(path)
}

const backgrounds = join(here, 'abastevo-backdrops.png')
const scenes = {
  'precos-anp': ['PREÇOS DA ANP', 0, 104],
  'posto-a-posto': ['COMPARAÇÃO', 1, 112],
  'mapa-offline': ['MAPA OFFLINE', 2, 100],
  tanque: ['CUSTO DO TANQUE', 3, 95],
  historico: ['HISTÓRICO', 4, 106],
  'veiculos-premium': ['ABASTEVO PREMIUM', 5, 106]
}

function phoneScene (item) {
  const [tag, index, size] = scenes[item.name]
  const accent = index === 5 ? '#FFDA82' : '#83F6BB'
  const href = authenticCapture(item.shot)
  // Each photo occupies one cell of the 3 × 2 contact sheet. Inset the
  // frame to leave a few pixels of bleed at each edge.
  const x = -10 - (index % 3) * 1100
  const y = -8 - Math.floor(index / 3) * 750.5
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
      <linearGradient id="rim">
        <stop stop-color="#555C59"/><stop offset=".14" stop-color="#CBD8D3"/>
        <stop offset=".38" stop-color="#535A56"/><stop offset=".89" stop-color="#B9C4BF"/>
        <stop offset="1" stop-color="#4E504E"/>
      </linearGradient>
    </defs>
    <rect width="1080" height="1920" fill="#080F0E"/>
    <g clip-path="url(#background)">
      <image xlink:href="${url(backgrounds)}" x="${x}" y="${y}" width="3300" height="1501"/>
      <rect width="1080" height="728" fill="url(#shade)"/>
      <rect width="1080" height="728" fill="url(#fade)"/>
    </g>
    <rect x="76" y="83" width="45" height="8" rx="4" fill="${accent}"/>
    ${type(142, 98, 33, accent, tag, '0.09em')}
    ${type(69, 246, size, '#FFFFFF', item.headline[0])}
    ${type(69, 358, size, accent, item.headline[1])}
    <clipPath id="screen"><rect x="92" y="538" width="896" height="1592.89" rx="67"/></clipPath>
    <rect x="72" y="518" width="936" height="1633" rx="87" fill="#050605" stroke="url(#rim)" stroke-width="7"/>
    <image xlink:href="${href}" x="92" y="538" width="896" height="1592.89" clip-path="url(#screen)"/>`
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
  function render (file, width, height, content, item) {
    const path = join(out, file)
    const page = join(work, basename(file) + '.svg')
    writeFileSync(page, `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"
      width="${width}" height="${height}" viewBox="0 0 ${width} ${height}">${content}</svg>`)
    execFileSync('inkscape', [page, '--export-type=png', '--export-png-color-mode=RGB_8', '--export-filename=' + path], { env })
    const sha256 = checkPNG(path, width, height)
    if (item) files.push({ file, width, height, alt: item.alt, source: item.shot, sha256 })
    console.log(file, width, height, sha256)
  }

  assert.equal(phone.length, 6)
  assert.equal(new Set(phone.map(item => item.shot)).size, phone.length)
  ;[feature, ...phone].forEach(validateText)
  mkdirSync(join(out, 'phone'), { recursive: true })
  render('feature-graphic-1024x500.png', 1024, 500,
    cover(feature), feature)
  phone.forEach((item, index) => render(`phone/0${index + 1}-${item.name}.png`, 1080, 1920, phoneScene(item), item))
  writeFileSync(join(out, 'pt-BR.json'), JSON.stringify(files, null, 2) + '\n')
  const thumbnails = files.slice(1).map(({ file }, i) =>
    `<image xlink:href="${url(join(out, file))}" x="${18 + i * 240}" y="552" width="225" height="400"/>`)
  render('preview.png', 1460, 972, `<rect width="1460" height="972" fill="#e6e7e1"/>
    <image xlink:href="${url(join(out, files[0].file))}" x="218" y="24" width="1024" height="500"/>${thumbnails.join('')}`)
}

if (process.argv.length !== 3) throw new Error('Usage: node build_play_kit.mjs OUTPUT_DIRECTORY')
const work = mkdtempSync(join(tmpdir(), 'abastevo-art-'))
try {
  build(resolve(process.argv[2]), work)
} finally {
  rmSync(work, { recursive: true, force: true })
}
