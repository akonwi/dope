// Read one document's fenced code blocks and return one HTML fragment per block.
import { bundledLanguages, createHighlighter } from 'shiki'
import ard from './ard.mjs'
import { ardTheme } from './theme.mjs'

const blocks = await Bun.stdin.json()
const languages = blocks.map(({ language }) => {
  const label = language.toLowerCase()
  return label === 'ard' || Object.hasOwn(bundledLanguages, label) ? label : 'text'
})
const [light, dark] = await Promise.all([ardTheme(false), ardTheme(true)])
const highlighter = await createHighlighter({
  themes: [light, dark],
  langs: [...new Set(languages)].flatMap((lang) => lang === 'ard' ? ard : lang === 'text' ? [] : [lang]),
})

try {
  const html = blocks.map(({ code }, index) => highlighter.codeToHtml(code, {
    lang: languages[index],
    themes: { light: light.name, dark: dark.name },
    defaultColor: 'light',
  }))
  process.stdout.write(JSON.stringify(html))
} finally {
  highlighter.dispose()
}
