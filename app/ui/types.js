'use strict';
// The content types, grouped by what people want to do. Names and
// descriptions are in lang/.
const typeGroups = {
  simple: ['MultiChoice', 'TrueFalse', 'Blanks', 'DragText', 'MarkTheWords'],
  questions: ['QuestionSet', 'SingleChoiceSet', 'Summary', 'Essay', 'SortParagraphs', 'Dictation', 'ArithmeticQuiz', 'GuessTheAnswer'],
  pictures: ['DragQuestion', 'ImageHotspots', 'ImageHotspotQuestion', 'ImagePair', 'ImageSequencing', 'ImageSlider', 'ImageJuxtaposition', 'Agamotto', 'Collage'],
  cards: ['Dialogcards', 'Flashcards', 'MemoryGame', 'Crossword', 'FindTheWords', 'GameMap'],
  longer: ['InteractiveVideo', 'CoursePresentation', 'InteractiveBook', 'Column', 'BranchingScenario', 'DocumentationTool'],
  show: ['Accordion', 'Timeline', 'Chart', 'Audio'],
};
