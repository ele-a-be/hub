export type AttachmentLang = 'en' | 'es' | 'fr' | 'de' | 'pt' | 'it';

const LANGS: AttachmentLang[] = ['en', 'es', 'fr', 'de', 'pt', 'it'];

type AttachmentKey =
  | 'attach'
  | 'attachHint'
  | 'drop'
  | 'remove'
  | 'uploading'
  | 'uploadFailed'
  | 'tooMany'
  | 'tooLarge'
  | 'totalTooLarge'
  | 'download'
  | 'imageAlt'
  | 'fileIcon';

const dictionaries: Record<AttachmentLang, Record<AttachmentKey, string>> = {
  en: {
    attach: 'Attach files',
    attachHint: 'Up to 5 files · 10 MB each · 25 MB total',
    drop: 'Drop files here to attach',
    remove: 'Remove {name}',
    uploading: 'Uploading attachments…',
    uploadFailed: 'Unable to upload attachments',
    tooMany: 'You can attach up to {n} files.',
    tooLarge: '“{name}” exceeds {size}.',
    totalTooLarge: 'Attachments exceed {size} in total.',
    download: 'Download {name}',
    imageAlt: 'Image attachment {name}',
    fileIcon: 'File attachment {name}',
  },
  es: {
    attach: 'Adjuntar archivos',
    attachHint: 'Hasta 5 archivos · 10 MB cada uno · 25 MB en total',
    drop: 'Suelta los archivos aquí para adjuntarlos',
    remove: 'Quitar {name}',
    uploading: 'Subiendo adjuntos…',
    uploadFailed: 'No se pudieron subir los adjuntos',
    tooMany: 'Puedes adjuntar hasta {n} archivos.',
    tooLarge: '«{name}» supera {size}.',
    totalTooLarge: 'Los adjuntos superan {size} en total.',
    download: 'Descargar {name}',
    imageAlt: 'Imagen adjunta {name}',
    fileIcon: 'Archivo adjunto {name}',
  },
  fr: {
    attach: 'Joindre des fichiers',
    attachHint: 'Jusqu’à 5 fichiers · 10 Mo chacun · 25 Mo au total',
    drop: 'Déposez les fichiers ici pour les joindre',
    remove: 'Retirer {name}',
    uploading: 'Envoi des pièces jointes…',
    uploadFailed: 'Impossible d’envoyer les pièces jointes',
    tooMany: 'Vous pouvez joindre jusqu’à {n} fichiers.',
    tooLarge: '« {name} » dépasse {size}.',
    totalTooLarge: 'Les pièces jointes dépassent {size} au total.',
    download: 'Télécharger {name}',
    imageAlt: 'Image jointe {name}',
    fileIcon: 'Fichier joint {name}',
  },
  de: {
    attach: 'Dateien anhängen',
    attachHint: 'Bis zu 5 Dateien · je 10 MB · insgesamt 25 MB',
    drop: 'Dateien hier ablegen, um sie anzuhängen',
    remove: '{name} entfernen',
    uploading: 'Anhänge werden hochgeladen…',
    uploadFailed: 'Anhänge konnten nicht hochgeladen werden',
    tooMany: 'Du kannst bis zu {n} Dateien anhängen.',
    tooLarge: '„{name}“ überschreitet {size}.',
    totalTooLarge: 'Die Anhänge überschreiten insgesamt {size}.',
    download: '{name} herunterladen',
    imageAlt: 'Bildanhang {name}',
    fileIcon: 'Dateianhang {name}',
  },
  pt: {
    attach: 'Anexar arquivos',
    attachHint: 'Até 5 arquivos · 10 MB cada · 25 MB no total',
    drop: 'Solte os arquivos aqui para anexar',
    remove: 'Remover {name}',
    uploading: 'Enviando anexos…',
    uploadFailed: 'Não foi possível enviar os anexos',
    tooMany: 'Você pode anexar até {n} arquivos.',
    tooLarge: '“{name}” excede {size}.',
    totalTooLarge: 'Os anexos excedem {size} no total.',
    download: 'Baixar {name}',
    imageAlt: 'Imagem anexada {name}',
    fileIcon: 'Arquivo anexado {name}',
  },
  it: {
    attach: 'Allega file',
    attachHint: 'Fino a 5 file · 10 MB ciascuno · 25 MB in totale',
    drop: 'Trascina i file qui per allegarli',
    remove: 'Rimuovi {name}',
    uploading: 'Caricamento allegati…',
    uploadFailed: 'Impossibile caricare gli allegati',
    tooMany: 'Puoi allegare fino a {n} file.',
    tooLarge: '«{name}» supera {size}.',
    totalTooLarge: 'Gli allegati superano {size} in totale.',
    download: 'Scarica {name}',
    imageAlt: 'Immagine allegata {name}',
    fileIcon: 'File allegato {name}',
  },
};

function detectAttachmentLang(): AttachmentLang {
  if (typeof window !== 'undefined') {
    try {
      const stored = window.localStorage.getItem('hub-lang');
      if (stored && (LANGS as string[]).includes(stored)) return stored as AttachmentLang;
    } catch {
      // Ignore storage access errors.
    }
  }
  if (typeof navigator !== 'undefined') {
    const candidates = navigator.languages?.length ? navigator.languages : [navigator.language];
    for (const candidate of candidates) {
      if (!candidate) continue;
      const code = candidate.toLowerCase().split('-')[0];
      if ((LANGS as string[]).includes(code)) return code as AttachmentLang;
    }
  }
  return 'en';
}

let currentLang: AttachmentLang | null = null;

export function attachmentLocale(): AttachmentLang {
  if (!currentLang) currentLang = detectAttachmentLang();
  return currentLang;
}

export function ta(key: AttachmentKey, vars?: Record<string, string | number>): string {
  const lang = attachmentLocale();
  let text = dictionaries[lang]?.[key] ?? dictionaries.en[key] ?? key;
  if (vars) {
    for (const [name, value] of Object.entries(vars)) {
      text = text.replaceAll(`{${name}}`, String(value));
    }
  }
  return text;
}
