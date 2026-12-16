import { algorithms, dither, generate, palettes, presets } from "./assets/diths.js"

const looks = await presets()
const duo = looks.find(p => p.id === "risograph-duo").recipe
Object.assign(duo.preprocess, { auto_levels: false, contrast: 0, saturation: 1.6 })
duo.dither.color_space = "srgb"
postMessage({ catalog: {
  presets: looks,
  algorithms: await algorithms(),
  palettes: (await palettes()).filter(p => p.colors.every(c => c.startsWith("#")))
} })

let source, result

onmessage = async ({ data: { id, pixels, options, format, samples, pattern } }) => {
  try {
    if (format) {
      const blob = format === "json"
        ? new Blob([JSON.stringify(result.recipe, null, 2)], { type: "application/json" })
        : result.toBlob(format)
      postMessage({ id, blob, format })
      return
    }
    if (pattern) {
      const image = await generate(pattern, {
        canvasWidth: 1200, canvasHeight: 800, palette: "gray16", strength: 0
      })
      postMessage({ id, pattern, image: image.toImageData() })
      return
    }
    if (pixels) source = pixels
    result = await dither(source, options)
    postMessage({ id, image: result.toImageData(), inks: result.palette })
    if (samples) {
      const previews = []
      for (const preset of samples.names) {
        const small = await dither(samples.image, { recipe: looks.find(p => p.id === preset).recipe, pixelSize: 1 })
        previews.push(small.toImageData())
      }
      postMessage({ id, previews })
    }
  } catch (error) {
    postMessage({ id, format, pattern, error: error.message })
  }
}
