import MarkdownIt from "markdown-it"

// html 关闭，避免发布说明里的原始 HTML 被注入页面。
const md = new MarkdownIt({
  html: false,
  linkify: true,
  breaks: true,
})

const defaultLinkOpen = md.renderer.rules.link_open
md.renderer.rules.link_open = (tokens, idx, options, env, renderer) => {
  tokens[idx].attrSet("target", "_blank")
  tokens[idx].attrSet("rel", "noopener noreferrer")
  return defaultLinkOpen
    ? defaultLinkOpen(tokens, idx, options, env, renderer)
    : renderer.renderToken(tokens, idx, options)
}

export function renderMarkdown(source: string): string {
  return md.render(source)
}
