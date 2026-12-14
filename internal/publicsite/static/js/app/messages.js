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
  too_many_zones: 'Has añadido muchas zonas hoy. Espera un poco antes de añadir más.',
  area_spain_admin_only:
    'Las zonas de España vienen de las listas del INE y no se pueden añadir desde aquí. Elige la más cercana.',
  area_root_admin_only: 'No se pueden añadir países.',
  duplicate_area: 'Ya hay una zona con ese nombre ahí dentro: búscala y elígela.',
  area_kind_required: 'Di qué clase de zona es (Municipio, Valle, Barrio…).',
  area_name_required: 'Escribe el nombre de la zona.',
  area_text_too_long: 'El nombre o la clase de la zona es demasiado largo.',
  unknown_area: 'Esa zona ya no existe. Búscala otra vez.',
  invalid_place_visibility: 'Esa combinación de niveles no vale.',
  visibility_too_open:
    'Dónde está, el contenido y quién lo cambia no pueden estar más abiertos que el lugar.',
  place_protected: 'Un lugar protegido no puede estar abierto a nadie.',
  invalid_grant: 'Ese permiso no vale: revisa la organización, el nombre y qué puede hacer.',
  duplicate_grant: 'Esa persona o grupo ya tiene un permiso.',
  too_many_grants: 'Un lugar tiene como mucho 50 permisos.',
  system_name_required: 'Escribe el nombre del sistema.',
  system_name_too_long: 'El nombre del sistema es demasiado largo: como mucho 200 caracteres.',
  duplicate_system: 'Ya hay un sistema con ese nombre.',
  unknown_place: 'Esa cavidad ya no está.',
  not_a_cavity: 'Solo una cavidad puede estar en un sistema.',
  area_has_children: 'Tiene otras zonas dentro: no se puede borrar.',
  area_in_use: 'Tiene lugares: no se puede borrar.',
  place_in_use: 'Hay otros servicios que usan este lugar: no se puede borrar.',
  area_move_cycle: 'No se puede mover una zona dentro de sí misma ni de una zona suya.',
  duplicate_place_type: 'Ya hay un tipo con ese nombre.',
  duplicate_subtype: 'Ya hay una clase con ese nombre.',
  duplicate_geology: 'Ya hay una geología con ese nombre.',
  place_type_name_required: 'Escribe el nombre del tipo.',
  subtype_name_required: 'Escribe el nombre de la clase.',
  geology_name_required: 'Escribe el nombre de la geología.',
  fixed_place_type: 'Cavidad y Cañón son fijos: no se pueden cambiar.',
  place_type_in_use: 'Hay lugares de este tipo: no se puede borrar.',
  subtype_in_use: 'Hay lugares de esta clase: no se puede borrar.',
  geology_in_use: 'Hay lugares con esta geología: no se puede borrar.',
  invalid_report: 'Cuéntanos qué pasa en unas pocas frases (entre 3 y 1000 caracteres).',
};

function messageFor(error) {
  return MESSAGES[error?.code] || error?.message || 'Ha habido un problema.';
}

export { MESSAGES, messageFor };
