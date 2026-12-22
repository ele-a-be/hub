import { mount } from 'svelte';
import './preview.css';
import PreviewApp from './PreviewApp.svelte';

// Standalone design preview: no service worker, no API calls.
mount(PreviewApp, { target: document.getElementById('preview-app')! });
