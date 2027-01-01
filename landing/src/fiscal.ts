// Synthetic example only. Keep amounts in centavos until formatted for display.
export function simulate(sold: number): { remaining: number; cents: number } {
  if (!Number.isInteger(sold) || sold < 1 || sold > 24) throw new RangeError('quantity');
  return { remaining: 24 - sold, cents: sold * 3850 };
}

function enableSimulation() {
  const input = document.querySelector<HTMLInputElement>('#fiscal-quantity');
  const sold = document.getElementById('fi-sold');
  const stock = document.getElementById('fi-stock');
  const level = document.querySelector<HTMLMeterElement>('#fi-level');
  const total = document.querySelector<HTMLOutputElement>('#fi-total');
  if (!input || !sold || !stock || !level || !total) return;
  const currency = new Intl.NumberFormat('pt-BR', { style: 'currency', currency: 'BRL' });
  const update = () => {
    const quantity = input.valueAsNumber;
    const { remaining, cents } = simulate(quantity);
    sold.textContent = quantity + ' un.';
    stock.textContent = remaining + ' un.';
    level.value = remaining;
    level.textContent = remaining + ' de 24';
    total.value = currency.format(cents / 100);
  };
  input.addEventListener('input', update);
  update();
  input.disabled = false;
}

if (typeof document !== 'undefined') enableSimulation();
