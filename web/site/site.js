'use strict';
// Checks the exercise at the top. Without this script the page works too,
// only the exercise is missing.
const quiz = document.querySelector('.quiz');
quiz.hidden = false;
const boxes = [...quiz.querySelectorAll('input')];
const notes = quiz.querySelectorAll('label span + span');
const answer = quiz.querySelector('output');
const clear = () => { for (const note of notes) note.hidden = true; answer.textContent = ''; };
quiz.addEventListener('change', clear);
quiz.querySelector('button').addEventListener('click', () => {
  clear();
  boxes.forEach((box, i) => { if (box.checked) notes[i].hidden = false; });
  const right = boxes.every((box) => box.checked === box.hasAttribute('data-right'));
  answer.textContent = right ? answer.dataset.right : boxes.some((box) => box.checked) ? answer.dataset.wrong : answer.dataset.none;
});
