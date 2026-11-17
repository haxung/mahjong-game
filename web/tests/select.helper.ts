import type { Locator } from '@playwright/test';

export async function chooseOption(control: Locator, value: string) {
  await control.click();
  await control.page().getByRole('listbox').locator(`[data-value="${value}"]`).click();
}
