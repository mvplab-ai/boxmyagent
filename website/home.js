'use strict';
(() => {
  const list = document.querySelector('.install-tabs');
  if (!list) return;
  const tabs = Array.from(list.querySelectorAll('[role=tab]'));
  const panels = tabs.map(tab => document.getElementById(tab.getAttribute('aria-controls')));
  function select(index) {
    tabs.forEach((tab, i) => {
      tab.setAttribute('aria-selected', String(i === index));
      tab.tabIndex = i === index ? 0 : -1;
      panels[i].hidden = i !== index;
    });
  }
  tabs.forEach((tab, i) => {
    panels[i].setAttribute('role', 'tabpanel');
    panels[i].setAttribute('aria-labelledby', tab.id);
    tab.onclick = () => select(i);
    tab.onkeydown = event => {
      const keys = {ArrowLeft: i - 1, ArrowRight: i + 1, Home: 0, End: tabs.length - 1};
      if (!Object.hasOwn(keys, event.key)) return;
      event.preventDefault();
      const next = (keys[event.key] + tabs.length) % tabs.length;
      select(next);
      tabs[next].focus();
    };
  });
  select(0);
  list.hidden = false;
})();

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

(() => {
  const selector = document.querySelector('.timing-choice');
  if (!selector) return;
  const task = selector.querySelector('#workload');
  const metric = selector.querySelector('#percentile');
  function showTimings() {
    for (const panel of document.querySelectorAll('[data-chart]')) {
      panel.hidden = panel.dataset.chart !== task.value + '-' + metric.value;
    }
  }
  selector.hidden = false;
  selector.addEventListener('change', showTimings);
  showTimings();
})();
