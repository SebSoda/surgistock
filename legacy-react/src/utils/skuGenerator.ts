import { Product } from '../types';

/**
 * Extracts a 2-letter uppercase code from a category or subcategory name.
 * Priority:
 * 1. If 2+ significant words (ignoring prepositions 'de', 'y', 'en', 'la', 'el'), take first letter of each.
 *    e.g. "Equipos de Poder" -> "EP", "Fresas y Brocas" -> "FB", "Piezas de Mano" -> "PM"
 * 2. If single word or after filtering only 1 word remains: take first 2 letters.
 *    e.g. "Consolas" -> "CO", "Esterilización" -> "ES", "Diamante" -> "DI"
 */
export function getTwoLetterCode(name: string): string {
  if (!name || !name.trim()) return 'XX';
  const ignoredWords = new Set(['de', 'del', 'y', 'e', 'en', 'para', 'la', 'el', 'los', 'las', 'con']);
  const words = name
    .trim()
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '') // remove accents
    .replace(/[^a-zA-Z0-9\s]/g, '')
    .split(/\s+/)
    .filter((w) => w.length > 0 && !ignoredWords.has(w.toLowerCase()));

  if (words.length >= 2) {
    return (words[0][0] + words[1][0]).toUpperCase();
  } else if (words.length === 1 && words[0].length >= 2) {
    return words[0].slice(0, 2).toUpperCase();
  } else if (words.length === 1 && words[0].length === 1) {
    return (words[0] + 'X').toUpperCase();
  }

  return name.slice(0, 2).toUpperCase() || 'XX';
}

/**
 * Generates an automated surgical SKU:
 * [CatCode]-[SubCode]-[Sequence >= 1000]
 * e.g. "EP-CO-1000", "EP-PM-1000", "ES-CA-1000"
 */
export function generateAutomatedSku(
  categoryName: string,
  subcategoryName: string,
  existingProducts: Product[]
): string {
  const catCode = getTwoLetterCode(categoryName);
  const subCode = subcategoryName && subcategoryName.trim() ? getTwoLetterCode(subcategoryName) : 'GE';
  const prefix = `${catCode}-${subCode}`;

  // Find all existing products with this prefix and extract their number
  const regex = new RegExp(`^${prefix}-(\\d+)$`, 'i');
  let highestNumber = 999;

  for (const product of existingProducts) {
    const match = product.sku.match(regex);
    if (match) {
      const num = parseInt(match[1], 10);
      if (!isNaN(num) && num > highestNumber) {
        highestNumber = num;
      }
    }
  }

  const nextNumber = highestNumber + 1;
  return `${prefix}-${nextNumber}`;
}
