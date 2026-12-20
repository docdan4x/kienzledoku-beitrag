import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import install_server as server


class VariantStart(unittest.TestCase):
    def test_only_selected_builds_are_required(self):
        catalog=json.loads((Path(__file__).resolve().parents[1]/'models.json').read_text())
        allq=[key for key in catalog if key.startswith('qwen4-35b')]
        self.assertEqual(len(allq),3)
        for models, variants in [(['bonsai2-27b-ptq1'],['prism']), (allq,['qwen4']),
                                 (allq+['bonsai2-27b-ptq1'],['prism','qwen4']),
                                 (['9b-q4',*allq],['default','qwen4'])]:
            with self.subTest(models=models), tempfile.TemporaryDirectory() as tmp:
                root=Path(tmp)
                (root/'bin').mkdir()
                with patch.object(server,'STATE',root),patch.object(server,'BASE',root),patch.object(server,'catalog',return_value=catalog):
                    cfg={'Models':models}
                    hardware={'compute_capability':'8.6'}
                    self.assertEqual(server.required_llama_variants(cfg),variants)
                    for variant in variants:
                        suffix='' if variant=='default' else '-'+variant
                        (root/('llama-build'+suffix+'.json')).write_text(json.dumps(hardware))
                        (root/'bin'/('llama-server'+suffix)).touch()
                    server.check_llama_builds(cfg,hardware)
                    with self.assertRaisesRegex(ValueError,'GPU'):
                        server.check_llama_builds(cfg,{'compute_capability':'9.0'})
                    (root/('llama-build'+suffix+'.json')).unlink()
                    with self.assertRaisesRegex(ValueError,'Build-Nachweis'):
                        server.check_llama_builds(cfg,hardware)

