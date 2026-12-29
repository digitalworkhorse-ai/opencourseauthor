<?php
// Prints the texts and form descriptions that the H5P core only offers in PHP.
// Usage: php scripts/h5p-semantics.php third_party/h5p/core > app/h5p_semantics.json
 foreach(['h5p.classes.php','h5p-metadata.class.php'] as $f) require $argv[1].'/'.$f;
class F{ function t($s,$r=[]){return $s;} function __call($n,$a){return null;} }
$v=(new ReflectionClass('H5PContentValidator'))->newInstanceWithoutConstructor(); $v->h5pF=new F;
$c=(new ReflectionClass('H5PCore'))->newInstanceWithoutConstructor(); $c->h5pF=new F;
echo json_encode(['metadataSemantics'=>$v->getMetadataSemantics(),'copyrightSemantics'=>$v->getCopyrightSemantics(),'l10n'=>$c->getLocalization()],JSON_UNESCAPED_UNICODE|JSON_UNESCAPED_SLASHES|JSON_PRETTY_PRINT);
