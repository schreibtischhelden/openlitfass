import { expect, test } from './fixtures.js';

const radio = (page, name) => page.getByRole('group', { name: 'Farbschema' }).getByRole('radio', { name });

async function chooseDarkByKeyboard(page) {
  await page.goto('/');
  await page.getByRole('link', { name: 'Einstellungen', exact: true }).click();
  await expect(radio(page, 'Wie das Gerät')).toBeChecked();
  // Space rather than the arrow keys: WebKit does not wrap around in a group.
  await radio(page, 'Dunkel').press('Space');
  await expect(radio(page, 'Dunkel')).toBeChecked();
}

test('a setting can be changed with the keyboard and survives a reload', async ({ page }) => {
  await chooseDarkByKeyboard(page);
  await expect(page.getByRole('status').filter({ hasText: 'Gespeichert' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Dunkles Farbschema' })).toHaveAttribute('aria-pressed', 'true');

  await page.reload();
  await expect(radio(page, 'Dunkel')).toBeChecked();
});

// Known bug https://github.com/schreibtischhelden/openlitfass/issues/313: the
// view is rebuilt after a change, and the focus is lost. When the fix lands,
// this test "unexpectedly passes": then remove the test.fail line.
test('the focus stays on the chosen setting', async ({ page }) => {
  await chooseDarkByKeyboard(page);
  // After the steps above, so that a failure there is reported as one.
  test.fail(true, 'focus is lost after a change, issue #313');
  await expect(radio(page, 'Dunkel')).toBeFocused({ timeout: 2000 });
});
