'use strict';
(() => {
  const fees = Array.from(document.querySelectorAll('[data-fee]'));
  const prices = [5, 7];
  const subtotal = prices.reduce((a, b) => a + b, 0);
  const original = document.querySelector('#before');
  const patch = document.querySelector('#after');
  let shipping = 3;
  function update(amount) {
    shipping = amount;
    for (const fee of fees) fee.setAttribute('aria-pressed', String(Number(fee.dataset.fee) === amount));
    const expected = subtotal + amount;
    document.querySelector('#expect').textContent = 'Expected $' + expected;
    original.textContent = (subtotal === expected ? 'Pass' : 'Fail') + ' · $' + subtotal;
    original.classList.toggle('fail', subtotal !== expected);
    patch.textContent = 'Pass · $' + expected;
  }
  for (const fee of fees) fee.onclick = () => update(Number(fee.dataset.fee));
  document.querySelector('#download').onclick = () => {
    const failure = shipping ? '<failure message="Expected ' + (subtotal + shipping) + ', got ' + subtotal + '"/>' : '';
    const xml = [
      '<?xml version="1.0" encoding="UTF-8"?>',
      '<testsuites name="BoxMyAgent browser demonstration" tests="2" failures="' + Number(Boolean(shipping)) + '">',
      '  <testsuite name="cart" tests="2" failures="' + Number(Boolean(shipping)) + '">',
      '    <properties><property name="shipping" value="' + shipping + '"/></properties>',
      '    <testcase name="original">' + failure + '</testcase>',
      '    <testcase name="patch"/>',
      '  </testsuite>',
      '</testsuites>', ''
    ].join('\n');
    const link = document.createElement('a');
    link.href = URL.createObjectURL(new Blob([xml], {type: 'application/xml'}));
    link.download = 'boxmyagent-sample.xml';
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 1500);
  };
})();
