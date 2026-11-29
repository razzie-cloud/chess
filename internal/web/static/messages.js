const chessText = (() => {
  'use strict';
  let messages;
  return (key, values = {}) => {
    messages ??= JSON.parse(document.body.dataset.messages);
    return messages[key].replace(/\{([a-z]+)\}/g, (placeholder, name) => values[name] ?? placeholder);
  };
})();
