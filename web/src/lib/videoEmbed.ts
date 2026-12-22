import { defaultBlockSpecs } from '@blocknote/core'

export interface VideoEmbed {
  provider: 'youtube' | 'vimeo'
  embedUrl: string
  title: string
}

const YOUTUBE_ID_RE = /^[a-zA-Z0-9_-]{11}$/
const VIMEO_ID_RE = /^\d{1,15}$/
const VIMEO_HASH_RE = /^[a-fA-F0-9]{6,32}$/

function parseYouTubeTimestamp(raw: string | null): number | null {
  if (!raw) return null
  const trimmed = raw.trim().toLowerCase()
  if (!trimmed) return null
  if (/^\d+$/.test(trimmed)) {
    const secs = Number.parseInt(trimmed, 10)
    return secs > 0 ? secs : null
  }
  const match = trimmed.match(/^(?:(\d+)h)?(?:(\d+)m)?(?:(\d+)s?)?$/)
  if (!match) return null
  const hours = match[1] ? Number.parseInt(match[1], 10) : 0
  const mins = match[2] ? Number.parseInt(match[2], 10) : 0
  const secs = match[3] ? Number.parseInt(match[3], 10) : 0
  const total = hours * 3600 + mins * 60 + secs
  return total > 0 ? total : null
}

/**
 * Parses supported YouTube and Vimeo URLs into strict, privacy-enhanced iframe embed URLs.
 * Returns null for any non-matching or malformed URL (falling back to native <video>).
 */
export function parseVideoEmbedUrl(rawUrl: string): VideoEmbed | null {
  const trimmed = rawUrl.trim()
  if (!trimmed) return null

  let parsed: URL
  try {
    parsed = new URL(trimmed)
  } catch {
    return null
  }
  if (parsed.protocol !== 'https:' && parsed.protocol !== 'http:') {
    return null
  }

  const host = parsed.hostname.toLowerCase()
  const segments = parsed.pathname.split('/').filter(Boolean)

  // YouTube
  if (
    host === 'youtu.be' ||
    host === 'www.youtu.be' ||
    host === 'youtube.com' ||
    host === 'www.youtube.com' ||
    host === 'm.youtube.com' ||
    host === 'music.youtube.com' ||
    host === 'youtube-nocookie.com' ||
    host === 'www.youtube-nocookie.com'
  ) {
    let videoId = ''
    if (host === 'youtu.be' || host === 'www.youtu.be') {
      videoId = segments[0] ?? ''
    } else if (segments[0] === 'watch') {
      videoId = parsed.searchParams.get('v') ?? ''
    } else if (
      segments.length >= 2 &&
      (segments[0] === 'embed' ||
        segments[0] === 'shorts' ||
        segments[0] === 'live' ||
        segments[0] === 'v')
    ) {
      videoId = segments[1] ?? ''
    }

    if (!YOUTUBE_ID_RE.test(videoId)) return null

    const start =
      parseYouTubeTimestamp(parsed.searchParams.get('start')) ??
      parseYouTubeTimestamp(parsed.searchParams.get('t'))
    const params = new URLSearchParams()
    if (start !== null) {
      params.set('start', String(start))
    }
    const qs = params.toString()
    return {
      provider: 'youtube',
      embedUrl: `https://www.youtube-nocookie.com/embed/${videoId}${qs ? `?${qs}` : ''}`,
      title: 'YouTube video player',
    }
  }

  // Vimeo
  if (host === 'vimeo.com' || host === 'www.vimeo.com' || host === 'player.vimeo.com') {
    let videoId = ''
    let privacyHash = parsed.searchParams.get('h') ?? ''

    if (host === 'player.vimeo.com') {
      if (segments[0] === 'video' && segments[1]) {
        videoId = segments[1]
      }
    } else if (segments.length >= 1) {
      if (VIMEO_ID_RE.test(segments[0])) {
        videoId = segments[0]
        if (segments[1] && VIMEO_HASH_RE.test(segments[1])) {
          privacyHash = segments[1]
        }
      } else if (segments[0] === 'manage' && segments[1] === 'videos' && segments[2]) {
        videoId = segments[2]
        if (segments[3] && VIMEO_HASH_RE.test(segments[3])) {
          privacyHash = segments[3]
        }
      } else if (
        (segments[0] === 'channels' || segments[0] === 'ondemand') &&
        segments[2] &&
        VIMEO_ID_RE.test(segments[2])
      ) {
        videoId = segments[2]
      } else if (
        (segments[0] === 'groups' || segments[0] === 'album' || segments[0] === 'showcase') &&
        (segments[2] === 'videos' || segments[2] === 'video') &&
        segments[3] &&
        VIMEO_ID_RE.test(segments[3])
      ) {
        videoId = segments[3]
      }
    }

    if (!VIMEO_ID_RE.test(videoId)) return null

    const params = new URLSearchParams({ dnt: '1' })
    if (privacyHash && VIMEO_HASH_RE.test(privacyHash)) {
      params.set('h', privacyHash)
    }
    let hashSuffix = ''
    if (/^#t=\d+(?:h\d+m\d+s|m\d+s|s)?$/i.test(parsed.hash)) {
      hashSuffix = parsed.hash
    }

    return {
      provider: 'vimeo',
      embedUrl: `https://player.vimeo.com/video/${videoId}?${params.toString()}${hashSuffix}`,
      title: 'Vimeo video player',
    }
  }

  return null
}

/**
 * Wraps BlockNote's built-in video block so direct video uploads/URLs continue rendering
 * as native <video> players while YouTube & Vimeo links render as responsive 16:9 embeds
 * with full BlockNote resize handles, captions, alignment, and toolbar controls.
 */
export function createEmbeddableVideoBlockSpec() {
  const baseVideoSpec = defaultBlockSpecs.video
  const baseRender = baseVideoSpec.implementation.render
  if (!baseRender) {
    return baseVideoSpec
  }

  type RenderFn = NonNullable<typeof baseRender>

  const customRender: RenderFn = function (block, editor) {
    const rendered = baseRender.call(this, block, editor)
    const embed = parseVideoEmbedUrl(block.props.url)
    if (!embed || !block.props.showPreview) {
      return rendered
    }

    const videoEl = rendered.dom.querySelector('video.bn-visual-media')
    if (!videoEl) {
      return rendered
    }

    const embedContainer = document.createElement('div')
    embedContainer.className = 'bn-visual-media kibinotes-video-embed'
    embedContainer.dataset.provider = embed.provider
    embedContainer.contentEditable = 'false'

    const iframe = document.createElement('iframe')
    iframe.src = embed.embedUrl
    iframe.title = block.props.caption || embed.title
    iframe.loading = 'lazy'
    iframe.allowFullscreen = true
    iframe.referrerPolicy = 'strict-origin-when-cross-origin'
    iframe.setAttribute(
      'allow',
      'accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture; web-share',
    )
    embedContainer.appendChild(iframe)

    videoEl.replaceWith(embedContainer)

    // Unlike <video>, an <iframe> has no intrinsic width; fill the container unless resized.
    if (!block.props.previewWidth) {
      const wrapper =
        rendered.dom instanceof HTMLElement &&
        rendered.dom.classList.contains('bn-file-block-content-wrapper')
          ? rendered.dom
          : rendered.dom.querySelector<HTMLElement>('.bn-file-block-content-wrapper')
      if (wrapper) {
        wrapper.style.width = '100%'
      }
    }

    return rendered
  }

  return {
    ...baseVideoSpec,
    implementation: {
      ...baseVideoSpec.implementation,
      render: customRender,
    },
  }
}
