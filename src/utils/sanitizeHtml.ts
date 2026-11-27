const ALLOWED_TAGS = new Set([
  'a',
  'b',
  'blockquote',
  'br',
  'code',
  'del',
  'div',
  'em',
  'h1',
  'h2',
  'h3',
  'h4',
  'h5',
  'h6',
  'hr',
  'i',
  'img',
  'li',
  'ol',
  'p',
  'pre',
  's',
  'span',
  'strong',
  'sub',
  'sup',
  'u',
  'ul'
])

const DROP_WITH_CONTENT = new Set([
  'base',
  'embed',
  'form',
  'iframe',
  'input',
  'link',
  'math',
  'meta',
  'object',
  'script',
  'style',
  'svg',
  'template'
])

const ALLOWED_ATTRIBUTES: Record<string, Set<string>> = {
  a: new Set(['href', 'rel', 'target', 'title']),
  img: new Set(['alt', 'height', 'src', 'title', 'width'])
}

const PRESENTATION_PROPERTIES = [
  'color',
  'background-color',
  'font-family',
  'font-size',
  'font-weight',
  'font-style',
  'line-height',
  'text-align',
  'text-decoration-line',
  'text-decoration-color',
  'display',
  'flex-direction',
  'flex-wrap',
  'align-items',
  'justify-content',
  'row-gap',
  'column-gap',
  'max-width',
  'box-shadow',
  ...['top', 'right', 'bottom', 'left'].flatMap((side) => [
    `margin-${side}`,
    `padding-${side}`,
    `border-${side}-color`,
    `border-${side}-style`,
    `border-${side}-width`
  ]),
  ...['top-left', 'top-right', 'bottom-left', 'bottom-right'].map((corner) => `border-${corner}-radius`)
]

function boundedLength(value: string, pixels: number, relative: number, percent: number): boolean {
  const match = value.match(/^(\d+(?:\.\d+)?|\.\d+)(px|em|rem|%)?$/)
  if (!match) return false
  const number = Number(match[1])
  return number <= (match[2] === 'px' ? pixels : match[2] === '%' ? percent : relative)
}

function presentationStyle(element: Element): string {
  const source = (element as HTMLElement).style
  const result = document.createElement('span').style
  for (const property of PRESENTATION_PROPERTIES) {
    // Read longhands so background images and shorthand extras never survive.
    const value = source.getPropertyValue(property).trim()
    if (!value || /(?:url|expression|image-set|var|env|attr)\s*\(|[\\<>@]/i.test(value)) continue
    if (property === 'display' && !['block', 'inline', 'inline-block', 'flex', 'inline-flex'].includes(value)) continue
    if (property === 'font-size' && !boundedLength(value, 32, 2, 200)) continue
    if (property === 'line-height' && value !== 'normal' && !boundedLength(value, 48, 3, 200)) continue
    if (/^(?:margin|padding)-|-gap$/.test(property) && value !== 'auto' && !boundedLength(value, 48, 3, 20)) continue
    if (/^border-.*-width$/.test(property) && !boundedLength(value, 8, 0.5, 0)) continue
    if (property.endsWith('-radius') && !boundedLength(value, 64, 4, 50)) continue
    if (property === 'box-shadow' && [...value.matchAll(/(-?\d+(?:\.\d+)?)(px|em|rem)/g)].some(([, number, unit]) => Math.abs(Number(number)) > (unit === 'px' ? 32 : 2))) continue
    // Do not carry !important from the source into the host page.
    result.setProperty(property, value)
  }
  return result.cssText
}

function isSafeUrl(value: string, image: boolean): boolean {
  const normalized = value.trim()
  if (!normalized) return false
  if (image && /^data:image\/(?:gif|jpeg|png|webp);base64,/i.test(normalized)) return true
  try {
    const parsed = new URL(normalized, window.location.origin)
    if (image) return parsed.protocol === 'http:' || parsed.protocol === 'https:'
    return ['http:', 'https:', 'mailto:', 'tel:'].includes(parsed.protocol)
  } catch {
    return false
  }
}

export function sanitizeHtml(value: unknown, options: { allowPresentationStyles?: boolean } = {}): string {
  if (typeof value !== 'string' || value === '') return ''

  const template = document.createElement('template')
  template.innerHTML = value

  for (const element of Array.from(template.content.querySelectorAll('*'))) {
    const tag = element.tagName.toLowerCase()
    if (!ALLOWED_TAGS.has(tag)) {
      if (DROP_WITH_CONTENT.has(tag)) {
        element.remove()
      } else {
        element.replaceWith(...Array.from(element.childNodes))
      }
      continue
    }

    const style = options.allowPresentationStyles ? presentationStyle(element) : ''
    const allowed = ALLOWED_ATTRIBUTES[tag] || new Set<string>()
    for (const attribute of Array.from(element.attributes)) {
      const name = attribute.name.toLowerCase()
      if (!allowed.has(name)) {
        element.removeAttribute(attribute.name)
      }
    }
    if (style) element.setAttribute('style', style)

    if (tag === 'a') {
      const href = element.getAttribute('href') || ''
      if (!isSafeUrl(href, false)) element.removeAttribute('href')
      if (element.getAttribute('target') === '_blank') element.setAttribute('rel', 'noopener noreferrer')
    }
    if (tag === 'img') {
      const src = element.getAttribute('src') || ''
      if (!isSafeUrl(src, true)) element.removeAttribute('src')
    }
  }

  return template.innerHTML
}
