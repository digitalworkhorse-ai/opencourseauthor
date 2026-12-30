'use strict';
// The content types, grouped by what people want to do. Names and
// descriptions are in lang/.
const typeGroups = {
  simple: ['MultiChoice', 'TrueFalse', 'Blanks', 'DragText', 'MarkTheWords'],
  questions: ['QuestionSet', 'SingleChoiceSet', 'Summary', 'Essay', 'SortParagraphs', 'Dictation', 'ArithmeticQuiz', 'GuessTheAnswer', 'StructureStrip', 'SpeakTheWords', 'SpeakTheWordsSet', 'PersonalityQuiz'],
  pictures: ['DragQuestion', 'ImageHotspots', 'ImageHotspotQuestion', 'ImageMultipleHotspotQuestion', 'ImagePair', 'ImageSequencing', 'ImageSlider', 'ImageJuxtaposition', 'Agamotto', 'Collage', 'ThreeImage'],
  cards: ['Dialogcards', 'Flashcards', 'MemoryGame', 'Crossword', 'FindTheWords', 'GameMap', 'AdventCalendar', 'ARScavenger'],
  longer: ['InteractiveVideo', 'CoursePresentation', 'InteractiveBook', 'Column', 'BranchingScenario', 'DocumentationTool'],
  show: ['Accordion', 'Timeline', 'Chart', 'Audio', 'InfoWall', 'KewArCode'],
};
