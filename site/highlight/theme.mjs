// Palette and token scopes from akonwi/ard website/astro.config.mjs.
// See ard-LICENSE for the upstream license.
import { bundledThemes } from 'shiki'

export async function ardTheme(isDark) {
  const palette = isDark
    ? {
        bg: "#181818",
        fg: "#E6E6E6",
        border: "#202127",
        comment: "#46474F",
        keyword: "#8B8B8B",
        punctuation: "#5C6974",
        string: "#C2C2C2",
        embedded: "#9592A4",
        constant: "#F9B98C",
        type: "#D8C6AA",
        namespace: "#E6E7A3",
        variable: "#E6E6E6",
      }
    : {
        bg: "#F5F1EB",
        fg: "#2B2A28",
        border: "#D7D0C7",
        comment: "#9B9389",
        keyword: "#7F786F",
        punctuation: "#938A80",
        string: "#5C5752",
        embedded: "#8A8398",
        constant: "#B97046",
        type: "#8D6F57",
        namespace: "#8D9146",
        variable: "#2B2A28",
      };

  const load = isDark ? bundledThemes['github-dark'] : bundledThemes['github-light']
  const { default: base } = await load()
  const theme = {
    ...base,
    name: isDark ? 'ard-dark' : 'ard-light',
    bg: palette.bg,
    fg: palette.fg,
    colors: {
      ...base.colors,
      'editor.background': palette.bg,
      'editor.foreground': palette.fg,
    },
    settings: [...(base.settings ?? base.tokenColors ?? [])],
  }

  theme.settings.push(
    {
      name: "Ard comments",
      scope: ["comment", "comment.line.double-slash.ard"],
      settings: { foreground: palette.comment },
    },
    {
      name: "Ard keywords",
      scope: [
        "keyword",
        "keyword.control",
        "keyword.control.ard",
        "keyword.control.import.ard",
        "keyword.declaration.function.ard",
        "keyword.declaration.type.ard",
        "keyword.declaration.variable.ard",
        "keyword.declaration.implementation.ard",
        "storage.modifier.ard",
        "keyword.operator.logical.ard",
      ],
      settings: { foreground: palette.keyword },
    },
    {
      name: "Ard operators and punctuation",
      scope: [
        "keyword.operator",
        "keyword.operator.ard",
        "punctuation",
        "punctuation.separator.key-value.ard",
        "punctuation.separator.comma.ard",
        "punctuation.bracket",
        "punctuation.bracket.angle.ard",
        "punctuation.section.group.begin.ard",
        "punctuation.section.group.end.ard",
        "punctuation.definition.string.begin.ard",
        "punctuation.definition.string.end.ard",
        "punctuation.section.interpolation.begin.ard",
        "punctuation.section.interpolation.end.ard",
      ],
      settings: { foreground: palette.punctuation },
    },
    {
      name: "Ard strings",
      scope: [
        "string",
        "string.quoted.double.ard",
        "string.quoted.raw.ard",
      ],
      settings: { foreground: palette.string },
    },
    {
      name: "Ard escapes and embedded",
      scope: [
        "constant.character.escape",
        "constant.character.escape.ard",
        "meta.interpolation.ard",
        "variable.language.ard",
      ],
      settings: { foreground: palette.embedded },
    },
    {
      name: "Ard numbers booleans and constants",
      scope: [
        "constant",
        "constant.numeric",
        "constant.numeric.ard",
        "constant.language.boolean",
        "constant.language.boolean.ard",
        "constant.other.enum-value.ard",
        "variable.language.wildcard.ard",
      ],
      settings: { foreground: palette.constant },
    },
    {
      name: "Ard functions",
      scope: ["entity.name.function", "entity.name.function.ard"],
      settings: { foreground: palette.constant },
    },
    {
      name: "Ard types",
      scope: [
        "entity.name.type",
        "entity.name.type.ard",
        "entity.name.type.parameter.ard",
        "support.type.builtin.ard",
      ],
      settings: { foreground: palette.type },
    },
    {
      name: "Ard namespaces",
      scope: ["entity.name.namespace.ard"],
      settings: { foreground: palette.namespace },
    },
    {
      name: "Ard variables and properties",
      scope: [
        "variable",
        "variable.other.definition.ard",
        "variable.other.member.ard",
        "variable.parameter",
        "variable.parameter.ard",
        "variable.language",
      ],
      settings: { foreground: palette.variable },
    }
  );

  // Keep Ard's hues while meeting text contrast against each code surface.
  theme.settings = theme.settings.map((entry) => {
    const color = entry.settings.foreground
    if (!color || !/^#[0-9a-f]{6}$/i.test(color)) return entry
    return {
      ...entry,
      settings: { ...entry.settings, foreground: readable(color, palette.bg, palette.fg) },
    }
  })
  return theme
}

const rgb = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16))
function luminance(channels) {
  const [r, g, b] = channels.map((byte) => {
    const s = byte / 255
    return s <= .04045 ? s / 12.92 : ((s + .055) / 1.055) ** 2.4
  })
  return .2126 * r + .7152 * g + .0722 * b
}

function readable(color, background, foreground) {
  const start = rgb(color)
  const end = rgb(foreground)
  const base = luminance(rgb(background))
  for (let step = 0; step < 100; step++) {
    const tint = start.map((channel, i) => Math.round(channel + (end[i] - channel) * step / 100))
    const level = luminance(tint)
    if ((Math.max(base, level) + .05) / (Math.min(base, level) + .05) >= 4.5) {
      return '#' + tint.map((byte) => byte.toString(16).padStart(2, '0')).join('')
    }
  }
  return foreground
}
