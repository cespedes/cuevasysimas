// What the person is told when the API refuses, by the code that it gives; anything else is said as the API says it.
const MESSAGES = {
  too_many_changes: 'Has hecho muchos cambios seguidos. Espera un rato y vuelve a intentarlo.',
  too_many_reports: 'Has enviado muchos avisos hoy. Espera un poco antes de enviar más.',
  text_too_long: 'Hay un texto demasiado largo.',
  too_many_points: 'Hay demasiados puntos.',
  forbidden: 'Esto no se puede hacer desde aquí.',
  unauthorized: 'Tu sesión ya no vale. Entra de nuevo y vuelve a intentarlo.',
  not_found: 'Este lugar ya no está.',
  too_many_uploads: 'Has añadido muchos ficheros hoy. Espera un poco antes de añadir más.',
  file_too_large: 'El fichero es demasiado grande: como mucho 10 MB.',
  file_required: 'Elige un fichero.',
  file_title_too_long: 'El pie es demasiado largo: como mucho 200 caracteres.',
  file_type_not_allowed: 'Solo se pueden añadir imágenes (JPEG, PNG, GIF o WebP) y PDF.',
  place_file_not_yours: 'Solo puede quitar un fichero quien lo añadió o quien gestiona el lugar.',
  invalid_resolution: 'La nota es demasiado larga: como mucho 500 caracteres.',
  invalid_reason: 'Cuenta el motivo en unas pocas frases (entre 3 y 500 caracteres).',
  is_moderator: 'Un moderador no se puede suspender.',
  not_a_site_person:
    'Esta persona no se registró en el sitio: si pertenece a otra organización, es esa organización quien decide.',
  invalid_hours: 'Elige hasta cuándo deshacer los cambios.',
  invalid_report: 'Cuéntanos qué pasa en unas pocas frases (entre 3 y 1000 caracteres).',
};

function messageFor(error) {
  return MESSAGES[error?.code] || error?.message || 'Ha habido un problema.';
}

export { MESSAGES, messageFor };
