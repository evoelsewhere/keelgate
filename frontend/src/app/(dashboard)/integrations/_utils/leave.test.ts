import { afterEach, describe, expect, it, vi } from 'vitest';
import { leaveTo, postManifest } from './leave';

afterEach(() => vi.restoreAllMocks());

describe('the ways out to GitHub', () => {
  it('posts the manifest and leaves no form behind', () => {
    const submit = vi.spyOn(HTMLFormElement.prototype, 'submit').mockImplementation(() => {});

    expect(postManifest('https://github.com/settings/apps/new?state=s', '{}')).toBe(true);
    expect(submit).toHaveBeenCalledOnce();
    expect(document.querySelector('form')).toBeNull();
  });

  it.each(['javascript:alert(1)', 'http://github.com/x', 'data:text/html,x', '/relative', ''])(
    'refuse %s',
    (address) => {
      const submit = vi.spyOn(HTMLFormElement.prototype, 'submit').mockImplementation(() => {});

      expect(postManifest(address, '{}')).toBe(false);
      expect(leaveTo(address)).toBe(false);
      expect(submit).not.toHaveBeenCalled();
    },
  );

  it('allow a stand-in for GitHub on this computer', () => {
    vi.spyOn(HTMLFormElement.prototype, 'submit').mockImplementation(() => {});

    expect(postManifest('http://github.localhost:9000/settings/apps/new', '{}')).toBe(true);
  });
});
