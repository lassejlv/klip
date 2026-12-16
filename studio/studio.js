const $ = id => document.getElementById(id)
const worker = new Worker("render.js", { type: "module" })
const featured = {
  "risograph-duo": "Riso duo", "mac-classic": "Classic", "blueprint": "Blueprint",
  "gameboy": "Game Boy", "woodcut": "Woodcut", "crt-amber": "Amber"
}
const patterns = { sphere: "Sphere", waves: "Waves", rings: "Rings", mesh: "Mesh", plasma: "Plasma" }
const sliders = {
  pixelSize: ["Pixel size", 1, 16, 1, " px"],
  strength: ["Strength", 0, 150, 100, "%"],
  brightness: ["Brightness", -100, 100, 100, ""],
  contrast: ["Contrast", -100, 100, 100, ""]
}
const menu = $("menu")
const stage = $("stage")
const original = $("original")
const output = $("result")
let catalog, options, mode = "result", zoom = 0, video, sourceURL
let revision = 0, sourceID = 0, loading = 0, rendering = false, queued, exportName

function theme(dark) {
  document.documentElement.classList.toggle("dark", dark)
  $("theme").ariaLabel = `Switch to ${dark ? "light" : "dark"} mode`
  const ctx = $("mark").getContext("2d")
  ctx.clearRect(0, 0, 28, 28)
  ctx.fillStyle = dark ? "#fff" : "#111"
  for (let y = 0; y < 7; y++) {
    for (let x = 0; x < 7; x++) {
      if (Math.hypot(x - 3, y - 3) > 3.5) continue
      const radius = Math.min(2.3, .55 + (x + y) * .2)
      ctx.beginPath()
      ctx.arc(2 + x * 4, 2 + y * 4, radius, 0, 2 * Math.PI)
      ctx.fill()
    }
  }
}
theme(localStorage.theme ? localStorage.theme === "dark" : matchMedia("(prefers-color-scheme: dark)").matches)
$("theme").onclick = () => {
  const dark = !document.documentElement.classList.contains("dark")
  theme(dark)
  localStorage.theme = dark ? "dark" : "light"
}

function icon(name) {
  const el = document.createElement("i")
  el.className = name
  return el
}

let trigger
function choose(button, items, current, pick) {
  button.ariaExpanded = "false"
  button.onclick = () => {
    if (button === trigger && menu.matches(":popover-open")) {
      menu.hidePopover()
      return
    }
    trigger = button
    const selected = current()
    menu.replaceChildren()
    for (const { id, name, colors } of items()) {
      const entry = document.createElement("button")
      entry.textContent = name
      if (colors) {
        const group = document.createElement("span")
        group.className = "colors"
        for (const color of colors) {
          const swatch = document.createElement("span")
          swatch.style.background = color
          group.append(swatch)
        }
        entry.prepend(group)
      }
      if (id === selected) {
        entry.append(icon("check"))
        entry.setAttribute("aria-current", "true")
      }
      entry.onclick = () => {
        menu.hidePopover()
        button.focus({ preventScroll: true })
        pick(id)
      }
      menu.append(entry)
    }
    menu.showPopover({ source: button })
    button.ariaExpanded = "true"
    const box = button.getBoundingClientRect()
    menu.style.left = `${Math.max(8, Math.min(box.right - menu.offsetWidth, innerWidth - menu.offsetWidth - 8))}px`
    const top = box.bottom + 5 + menu.offsetHeight <= innerHeight ? box.bottom + 5 : box.top - menu.offsetHeight - 5
    menu.style.top = `${Math.max(8, top)}px`
    const focus = menu.querySelector("[aria-current]") || menu.firstChild
    focus.focus({ preventScroll: true })
    focus.scrollIntoView({ block: "nearest" })
  }
}
menu.onbeforetoggle = e => {
  if (e.newState === "closed") trigger.ariaExpanded = "false"
}
menu.onkeydown = e => {
  const move = { ArrowDown: 1, ArrowUp: -1 }[e.key]
  if (move) {
    e.preventDefault()
    const index = [...menu.children].indexOf(document.activeElement)
    menu.children[(index + move + menu.children.length) % menu.children.length].focus()
  }
  if (e.key === "Escape") trigger.focus({ preventScroll: true })
}
window.onresize = () => menu.hidePopover()

function scaleToFit() {
  const css = getComputedStyle(stage)
  const width = stage.clientWidth - 2 * parseFloat(css.paddingLeft)
  const height = stage.clientHeight - 2 * parseFloat(css.paddingTop)
  return Math.min(width / original.width, height / original.height, 1)
}
function resize() {
  const factor = zoom || scaleToFit()
  $("art").style.width = `${Math.round(original.width * factor)}px`
  $("art").style.height = `${Math.round(original.height * factor)}px`
  $("scale").textContent = zoom ? Math.round(zoom * 100) + "%" : "Fit"
  $("smaller").disabled = factor <= scaleToFit()
  $("larger").disabled = factor >= 8
}
new ResizeObserver(resize).observe(stage)
$("scale").onclick = () => { zoom = 0; resize() }
$("smaller").onclick = () => {
  zoom = zoom / 1.5 > scaleToFit() ? zoom / 1.5 : 0
  resize()
}
$("larger").onclick = () => {
  zoom = Math.min(8, (zoom || scaleToFit()) * 1.5)
  resize()
  stage.scrollLeft = (stage.scrollWidth - stage.clientWidth) / 2
  stage.scrollTop = (stage.scrollHeight - stage.clientHeight) / 2
}

function compare() {
  for (const b of document.querySelectorAll("[data-mode]")) b.ariaPressed = b.dataset.mode === mode
  output.hidden = mode === "original"
  original.hidden = mode === "result"
  const split = $("split")
  split.hidden = mode !== "split"
  split.style.setProperty("--value", `${split.value}%`)
  output.style.clipPath = split.hidden ? "" : `inset(0 0 0 ${split.value}%)`
}
for (const b of document.querySelectorAll("[data-mode]")) {
  b.onclick = () => { mode = b.dataset.mode; compare() }
}
$("split").oninput = compare
compare()

function paint(canvas, image) {
  canvas.width = image.width
  canvas.height = image.height
  canvas.getContext("2d").putImageData(image, 0, 0)
}

function status(text, error = false) {
  $("status").classList.toggle("error", error)
  $("status").textContent = text
}

function startRender() {
  rendering = true
  worker.postMessage(queued)
  queued = null
}

function render(pixels) {
  if (!options || !sourceID) return
  if (pixels) {
    const sample = document.createElement("canvas")
    sample.width = 168
    sample.height = 112
    const ratio = Math.max(sample.width / pixels.width, sample.height / pixels.height)
    const w = sample.width / ratio, h = sample.height / ratio
    const ctx = sample.getContext("2d")
    ctx.drawImage(original, (pixels.width - w) / 2, (pixels.height - h) / 2, w, h, 0, 0, sample.width, sample.height)
    queued = { pixels, samples: { image: ctx.getImageData(0, 0, sample.width, sample.height), names: Object.keys(featured) } }
  }
  const { preset, ...settings } = options
  const recipe = catalog.presets.find(p => p.id === preset).recipe
  queued = { ...queued, id: ++revision, options: { recipe, ...settings } }
  $("export").disabled = true
  status("Rendering…")
  if (!rendering) startRender()
}

function drawInks(colors) {
  if (options.colors) return
  const inputs = [...$("inks").children]
  if (inputs.length === colors.length && inputs.every((input, i) => input.value === colors[i])) return
  $("inks").replaceChildren()
  colors.forEach((color, i) => {
    const input = document.createElement("input")
    input.type = "color"
    input.value = color
    input.title = color
    input.ariaLabel = `Ink ${i + 1}`
    input.oninput = () => {
      options.colors = [...$("inks").children].map(ink => ink.value)
      input.title = input.value
      $("palette").firstChild.textContent = "Custom"
      render()
    }
    $("inks").append(input)
  })
}

function applyPreset(preset) {
  const { preprocess: pre, dither, palette } = catalog.presets.find(p => p.id === preset).recipe
  options = {
    preset, algorithm: dither.algorithm, pixelSize: pre.pixel_size, strength: dither.strength,
    brightness: pre.brightness, contrast: pre.contrast, invert: pre.invert
  }
  if (palette.mode === "builtin") options.palette = palette.value
  for (const b of $("presets").children) b.ariaPressed = b.dataset.preset === preset
  $("all").firstChild.textContent = featured[preset] ? "All presets" : catalog.presets.find(p => p.id === preset).name
  $("algorithm").firstChild.textContent = catalog.algorithms.find(a => a.id === options.algorithm).name
  paletteLabel()
  for (const [key, [, , , scale]] of Object.entries(sliders)) {
    $(key).value = Math.round(options[key] * scale)
    updateSlider($(key))
  }
  $("invert").checked = options.invert
  render()
}

function paletteLabel() {
  const palette = catalog.palettes.find(p => p.id === options.palette)
  $("palette").firstChild.textContent = palette?.name ?? "Adaptive"
  if (palette) drawInks(palette.colors)
}

function updateSlider(input) {
  const ratio = (input.valueAsNumber - Number(input.min)) / (Number(input.max) - Number(input.min))
  input.style.setProperty("--value", `${ratio * 100}%`)
  input.previousElementSibling.lastChild.value = input.value + sliders[input.id][4]
}

function controls() {
  for (const [id, name] of Object.entries(featured)) {
    const button = document.createElement("button")
    button.dataset.preset = id
    button.append(document.createElement("canvas"), name)
    button.onclick = () => applyPreset(id)
    $("presets").append(button)
  }
  choose($("all"), () => catalog.presets, () => options.preset, applyPreset)
  choose($("algorithm"), () => catalog.algorithms, () => options.algorithm, id => {
    options.algorithm = id
    $("algorithm").firstChild.textContent = catalog.algorithms.find(a => a.id === id).name
    render()
  })
  choose($("palette"), () => catalog.palettes, () => options.colors ? null : options.palette, id => {
    delete options.colors
    options.palette = id
    paletteLabel()
    render()
  })
  for (const [key, [name, min, max, scale]] of Object.entries(sliders)) {
    const row = document.createElement("div")
    const label = document.createElement("label")
    label.htmlFor = key
    label.append(name, document.createElement("output"))
    const input = document.createElement("input")
    Object.assign(input, { id: key, type: "range", min, max })
    input.oninput = () => {
      updateSlider(input)
      options[key] = input.valueAsNumber / scale
      render()
    }
    row.append(label, input)
    $("sliders").append(row)
  }
  $("invert").onchange = e => { options.invert = e.target.checked; render() }
  $("reset").onclick = () => applyPreset(options.preset)
  applyPreset("risograph-duo")
}

function setPixels(image) {
  paint(original, image)
  $("dimensions").textContent = `${image.width} × ${image.height}`
  sourceID = revision + 1
  resize()
  render(image)
}

function capture(el) {
  const w = el.videoWidth || el.naturalWidth
  const h = el.videoHeight || el.naturalHeight
  const k = Math.min(1, 4096 / Math.max(w, h))
  const canvas = document.createElement("canvas")
  canvas.width = Math.max(1, Math.round(w * k))
  canvas.height = Math.max(1, Math.round(h * k))
  const ctx = canvas.getContext("2d")
  ctx.drawImage(el, 0, 0, canvas.width, canvas.height)
  return ctx.getImageData(0, 0, canvas.width, canvas.height)
}

function setSource(image, name, movie, url) {
  if (sourceURL) URL.revokeObjectURL(sourceURL)
  sourceURL = url
  video = movie
  zoom = 0
  $("filename").textContent = name
  $("scrub").hidden = !movie
  if (movie) {
    const time = $("time")
    time.max = Math.max(0, movie.duration - .01)
    time.value = 0
    time.nextElementSibling.value = "0.00s"
    time.style.setProperty("--value", "0%")
    time.oninput = () => {
      time.nextElementSibling.value = `${time.valueAsNumber.toFixed(2)}s`
      time.style.setProperty("--value", `${time.valueAsNumber / Number(time.max) * 100}%`)
      $("export").disabled = true
      movie.currentTime = time.valueAsNumber
    }
    movie.onseeked = () => { if (movie === video) setPixels(capture(movie)) }
  }
  setPixels(image)
}

async function load(url, name, movie, objectURL = false) {
  const id = ++loading
  const el = movie ? document.createElement("video") : new Image()
  status("Opening…")
  try {
    await new Promise((resolve, reject) => {
      el.onerror = reject
      if (movie) {
        el.onloadeddata = resolve
        el.muted = true
        el.preload = "auto"
      } else el.onload = resolve
      el.src = url
    })
    if (id === loading) {
      setSource(capture(el), name, movie ? el : null, objectURL ? url : null)
      return
    }
  } catch {
    if (id === loading) status("Can't open this file. Try a browser-supported image or video.", true)
  }
  if (objectURL) URL.revokeObjectURL(url)
}

function importFile(file) {
  if (file) load(URL.createObjectURL(file), file.name, file.type.startsWith("video/"), true)
}
$("open").onclick = () => $("file").click()
$("file").onchange = e => {
  importFile(e.target.files[0])
  e.target.value = ""
}
window.ondragover = event => {
  event.preventDefault()
  $("drop").hidden = false
}
window.ondragleave = e => { if (!e.relatedTarget) $("drop").hidden = true }
window.ondrop = e => {
  e.preventDefault()
  $("drop").hidden = true
  importFile(e.dataTransfer.files[0])
}
window.onpaste = e => importFile(e.clipboardData.files[0])

choose($("sources"), () => [
  { id: "open", name: "Import file…" }, { id: "sample", name: "Fuji.jpg" },
  ...Object.entries(patterns).map(([id, name]) => ({ id, name }))
], () => null, id => {
  if (id === "open") $("file").click()
  else if (id === "sample") load("fuji.jpg", "Fuji.jpg", false)
  else {
    status("Generating…")
    worker.postMessage({ id: ++loading, pattern: id })
  }
})

choose($("export"), () => [
  { id: "png", name: "PNG image" }, { id: "webp", name: "WebP image" },
  { id: "svg", name: "SVG vector" }, { id: "json", name: "Diths recipe (.json)" }
], () => null, format => {
  if (exportName || rendering || !sourceID) return
  exportName = `${$("filename").textContent.replace(/\.[^.]+$/, "")}-${options.preset}.${format}`
  $("export").disabled = true
  status("Exporting…")
  worker.postMessage({ id: revision, format })
})

function ready() {
  $("export").disabled = !!exportName || rendering || !sourceID || !!video?.seeking
  if (!$("export").disabled) status("Processed locally")
}

worker.onerror = () => status("Couldn't start the renderer. Reload to try again.", true)
worker.onmessage = ({ data }) => {
  if (data.catalog) {
    catalog = data.catalog
    controls()
    if (sourceID) setPixels(original.getContext("2d").getImageData(0, 0, original.width, original.height))
    else if (!loading) {
      const params = new URLSearchParams(location.hash.slice(1))
      const key = params.get("media")
      const name = params.get("name")
      if (key && name && /^[A-Z2-7]+$/.test(key)) load(`media/${key}`, name, params.has("video"))
      else load("fuji.jpg", "Fuji.jpg", false)
    }
  } else if (data.error) {
    if (data.format) {
      exportName = null
      ready()
    } else if (!data.pattern) {
      rendering = false
      if (queued) startRender()
    }
    status(data.error, true)
  } else if (data.pattern) {
    if (data.id === loading) setSource(data.image, patterns[data.pattern])
  } else if (data.previews) {
    if (data.id >= sourceID) data.previews.forEach((img, i) => paint($("presets").children[i].firstChild, img))
  } else if (data.blob) {
    const link = document.createElement("a")
    link.href = URL.createObjectURL(data.blob)
    link.download = exportName
    exportName = null
    link.click()
    setTimeout(() => URL.revokeObjectURL(link.href), 30000)
    ready()
  } else {
    rendering = false
    if (queued) startRender()
    if (data.id !== revision) return
    paint(output, data.image)
    drawInks(data.inks)
    ready()
  }
}
