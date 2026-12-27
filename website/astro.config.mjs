import starlight from '@astrojs/starlight';
import { defineConfig } from 'astro/config';
import { SITE, REPO } from './src/site.mjs';

// The documentation is at /docs, the landing page is src/pages/index.astro, and /demo belongs to the demo of the
// console, which scripts/add-demo.mjs copies into the finished build (README.md).
export default defineConfig({
  site: SITE,
  trailingSlash: 'always',
  // The default drops the space between a word and a link on the next line.
  compressHTML: true,
  prefetch: { prefetchAll: false },
  vite: {
    // The pictures of the README are in .github/assets, outside this folder.
    server: { fs: { allow: ['..'] } },
  },
  integrations: [
    starlight({
      title: 'keelgate',
      description: 'The documentation of keelgate, the open source platform to run your own agent factory.',
      disable404Route: true,
      favicon: '/favicon.svg',
      customCss: [
        '@fontsource-variable/geist/wght.css',
        '@fontsource-variable/geist-mono/wght.css',
        './src/styles/tokens.css',
        './src/styles/docs.css',
      ],
      components: {
        Head: './src/overrides/Head.astro',
        SiteTitle: './src/overrides/SiteTitle.astro',
        ThemeSelect: './src/components/ThemeToggle.astro',
        ThemeProvider: './src/components/ThemeProvider.astro',
        SocialIcons: './src/overrides/SocialIcons.astro',
      },
      expressiveCode: {
        themes: ['github-dark-high-contrast', 'github-light-high-contrast'],
        styleOverrides: {
          borderRadius: '0.75rem',
          borderColor: 'var(--line)',
          codeBackground: 'var(--surface)',
          codeFontFamily: 'var(--sl-font-mono)',
          codeFontSize: '0.8125rem',
          frames: {
            shadowColor: 'transparent',
            terminalBackground: 'var(--surface)',
            terminalTitlebarBackground: 'var(--surface)',
            terminalTitlebarBorderBottomColor: 'var(--line)',
            editorTabBarBackground: 'var(--background)',
            editorActiveTabBackground: 'var(--surface)',
          },
        },
      },
      editLink: { baseUrl: `${REPO}/edit/main/website/` },
      lastUpdated: false,
      sidebar: [
        {
          label: 'Start',
          items: ['docs', 'docs/start/try-it', 'docs/start/first-run', 'docs/start/server'],
        },
        {
          label: 'Concepts',
          items: [
            'docs/concepts/factories',
            'docs/concepts/agents',
            'docs/concepts/triggers',
            'docs/concepts/runs',
            'docs/concepts/environments',
            'docs/concepts/integrations',
            'docs/concepts/access',
            'docs/concepts/gateway',
            'docs/concepts/models-and-budgets',
            'docs/concepts/memory',
          ],
        },
        {
          label: 'Guides',
          items: [
            'docs/guides/github',
            'docs/guides/repository',
            'docs/guides/alerts',
            'docs/guides/skills',
            'docs/guides/call-models',
          ],
        },
        {
          label: 'Reference',
          items: [
            'docs/reference/keelgate-yml',
            'docs/reference/resources',
            'docs/reference/trigger-fields',
            'docs/reference/mcp-server',
          ],
        },
        {
          label: 'Operate',
          items: [
            'docs/operate/settings',
            'docs/operate/apply',
            'docs/operate/backup',
            'docs/operate/upgrade',
            'docs/operate/troubleshooting',
          ],
        },
      ],
    }),
  ],
});
