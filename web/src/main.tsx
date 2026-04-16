import React from 'react';
import ReactDOM from 'react-dom/client';
// @ts-expect-error PatternFly CSS import
import '@patternfly/react-core/dist/styles/base.css';
import { App } from './App';

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>
);
