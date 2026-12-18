-- Pokedaisy names its auto state "resume" (slots ss0..ss9): switch existing
-- Pokedaisy adapters to the {pdslot} placeholder that knows both.
UPDATE device_adapters
   SET state_template = replace(state_template, 'ss{slotn}', '{pdslot}'),
       state_thumb_template = replace(state_thumb_template, 'ss{slotn}', '{pdslot}')
 WHERE state_template LIKE '%ss{slotn}%';
