const rule = {
  meta: {
    type: 'problem',
    docs: {
      description:
        'Disallow raw <a> elements in JSX outside the Hades package. ' +
        'Use next/link inside a Hades component, or one of the app link components.',
    },
    messages: {
      noRawAnchor:
        'Raw <a> is not allowed. Use <Link> from next/link inside a Hades component ' +
        '(<Button asChild>, <NavItem asChild>), <NewTabLink> for an address that opens in a new tab, ' +
        'or <AppLink> and <ExternalLink> in text. ' +
        'See frontend/docs/reference/component-placement.md',
    },
    schema: [],
  },
  create(context) {
    return {
      JSXOpeningElement(node) {
        if (node.name.type === 'JSXIdentifier' && node.name.name === 'a') {
          context.report({ node, messageId: 'noRawAnchor' });
        }
      },
    };
  },
};

export default rule;
