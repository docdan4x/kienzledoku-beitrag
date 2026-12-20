"""„Mehrsprachig“: Schalter in Record, Formularfeld, Sprachwahl je Abschnitt, deutsche Dokumentation."""
import ast
import asyncio
from array import array
import importlib.util
import json
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest
from unittest import mock

import kienzledoku_asr_v6 as asr
import kienzledoku_config as config
import kienzledoku_speech as speech
from kienzledoku_document import DOCUMENT_LABELS
from kienzledoku_vad import AudioControls, speech_spans

ROOT = Path(__file__).resolve().parents[1]


def module(name, path):
    spec = importlib.util.spec_from_file_location(name, ROOT / path)
    value = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(value)
    return value


turbo = module('multilingual_turbo', 'server-windows/linux/runtime/turbo_asr.py')
mlx = module('multilingual_mlx', 'local-ai-macos/asr_server_mlx.py')
PCM = array('h', [1000] * 16000).tobytes()


def parsed(body, content_type):
    """Dasselbe Formular, gelesen von beiden Spracherkennungen."""
    return turbo.audio_input(content_type, body)[1], mlx.parse_multipart(content_type, body)[1]


def form(*fields):
    body = b'--b\r\nContent-Disposition: form-data; name="file"\r\n\r\n' + asr.wav_bytes_from_pcm(PCM) + b'\r\n'
    for name, value in fields:
        body += b'--b\r\nContent-Disposition: form-data; name="' + name + b'"\r\n\r\n' + value + b'\r\n'
    return body + b'--b--\r\n', 'multipart/form-data; boundary=b'


class ServerTests(unittest.TestCase):
    def test_both_servers_share_languages_and_threshold(self):
        self.assertEqual(turbo.MULTILINGUAL_LANGUAGES, mlx.MULTILINGUAL_LANGUAGES)
        self.assertEqual(turbo.MULTILINGUAL_MIN_PROBABILITY, mlx.MULTILINGUAL_MIN_PROBABILITY)
        self.assertNotIn('de', turbo.MULTILINGUAL_LANGUAGES)

    def test_foreign_language_only_when_clearly_not_german(self):
        cases = [
            ({'ru': .97, 'de': .01}, 'ru'),
            ({'de': .95, 'ru': .03}, 'de'),
            ({'ru': .6, 'de': .35}, 'de'),                  # unsicher
            ({'uk': .55, 'ru': .4, 'de': .02}, 'uk'),       # nah verwandt, aber sicher nicht Deutsch
            ({'is': .9, 'de': .05, 'en': .05}, 'de'),       # nicht unterstützt
            ({'en': .3, 'nn': .3, 'de': .2}, 'de'),         # kurzer Laut ohne klare Sprache
            ({'en': .94, 'de': .03}, 'de'),                 # so wirken kurze deutsche Antworten
            ({}, 'de'),
        ]
        for server in (turbo, mlx):
            for probabilities, expected in cases:
                with self.subTest(server=server.__name__, probabilities=probabilities):
                    self.assertEqual(expected, server.choose_language(probabilities))

    def test_broader_whisper_detection_only_on_longer_segments(self):
        for server in (turbo, mlx):
            for code in ('pt', 'fa', 'el', 'nl', 'cs', 'ja'):
                probs = {code: .96, 'de': .04}
                self.assertEqual('de', server.choose_language(probs, 1.99))
                self.assertEqual(code, server.choose_language(probs, 2.0))
            self.assertEqual('de', server.choose_language({'de': .07, 'nl': .93}, 10))
            self.assertEqual('ru', server.choose_language({'de': .02, 'ru': .98}, .5))

    def test_form_field_is_optional_and_strict(self):
        for fields, expected in [((), 'de'), (((b'language', b'de'),), 'de'),
                                 (((b'language', b'de'), (b'kienzledoku_multilingual', b'0')), 'de'),
                                 (((b'language', b'de'), (b'kienzledoku_multilingual', b'1')), 'auto'),
                                 (((b'kienzledoku_multilingual', b'TRUE'), (b'language', b'de')), 'auto'),
                                 (((b'language', b'auto'),), 'auto'), (((b'language', b'fr'),), 'fr')]:
            with self.subTest(fields=fields):
                self.assertEqual((expected, expected), parsed(*form(*fields)))
        body, content_type = form((b'kienzledoku_multilingual', b'vielleicht'))
        for read in (turbo.audio_input, mlx.parse_multipart):
            with self.assertRaises(ValueError):
                read(content_type, body)

    def test_turbo_detects_only_on_request(self):
        info = SimpleNamespace(language='ru', duration_after_vad=1)
        model = mock.Mock()
        model.transcribe.return_value = ((), info)
        model.detect_language.return_value = ('ru', .97, [('ru', .97), ('de', .01)])
        with mock.patch.dict('sys.modules', numpy=mock.MagicMock()), mock.patch.object(turbo, 'MODEL', model):
            plain = turbo.transcribe(PCM, 'de')
            model.detect_language.assert_not_called()
            self.assertEqual('de', model.transcribe.call_args.kwargs['language'])
            self.assertNotIn('multilingual', plain)
            reply = turbo.transcribe(PCM, 'auto')
            self.assertEqual('ru', model.transcribe.call_args.kwargs['language'])
            self.assertIs(True, reply['multilingual'])
            model.detect_language.return_value = ('de', .9, [('de', .9), ('ru', .05)])
            turbo.transcribe(PCM, 'auto')
            self.assertEqual('de', model.transcribe.call_args.kwargs['language'])

    def test_mlx_detects_only_on_request(self):
        decoder = mock.Mock()
        decoder.transcribe.return_value = {'text': 'Probe', 'language': 'pl'}
        with mock.patch.dict(mlx.RUNTIME, mlx_whisper=decoder), \
                mock.patch.object(mlx, 'language_probabilities', return_value={'pl': .97, 'de': .02}) as detect:
            self.assertNotIn('multilingual', mlx.transcribe_block(object(), 1, 'de'))
            detect.assert_not_called()
            reply = mlx.transcribe_block(object(), 1, 'auto')
        self.assertEqual('pl', decoder.transcribe.call_args.kwargs['language'])
        self.assertIs(True, reply['multilingual'])

    def test_standard_contract_remains_independent_of_translation(self):
        # Nur die beiden Prompt-Funktionen laden: Der ganze Commander braucht Python 3.11.
        for path in ('kienzledoku_commander/api.py', 'server-windows/linux/runtime/kienzledoku_commander/api.py'):
            tree = ast.parse((ROOT / path).read_text(encoding='utf-8'))
            tree.body = [node for node in tree.body if getattr(node, 'name', '') in ('technical_contract', 'active_prompt')]
            scope = {'json': json, 'DOCUMENT_LABELS': DOCUMENT_LABELS}
            exec(compile(tree, path, 'exec'), scope)
            with self.subTest(path=path):
                prompt = scope['active_prompt']('Eigener Prompt.', ('anamnese',))
                self.assertTrue(prompt.startswith('Eigener Prompt.'))
                self.assertNotIn('Schreibe alle Felder auf Deutsch', prompt)
                self.assertIn('"anamnese": ""', prompt)


class ClientTests(unittest.TestCase):
    job = {'id': 1, 'core_start': 0, 'core_end': 1, 'physical_start': 0, 'physical_end': 1,
           'is_final': True, 'reason': 'final'}

    def args(self, multilingual, events=None):
        return SimpleNamespace(asr='http://127.0.0.1:8179', audio_controls=AudioControls(False, -50, multilingual),
                               language='de', asr_api_key=None, asr_timeout=1, commander=None, quiet=True,
                               event_callback=events.append if events is not None else None)

    def test_request_is_unchanged_without_the_switch(self):
        body, content_type = asr._multipart_final_block(asr.wav_bytes_from_pcm(PCM), 'de')
        self.assertNotIn(b'kienzledoku_multilingual', body)
        self.assertEqual(('de', 'de'), parsed(body, content_type))

    def test_switch_keeps_german_for_older_servers(self):
        body, content_type = asr._multipart_final_block(asr.wav_bytes_from_pcm(PCM), 'de', multilingual=True)
        self.assertIn(b'name="language"\r\n\r\nde\r\n', body)
        self.assertEqual(('auto', 'auto'), parsed(body, content_type))

    def test_switch_splits_at_short_pauses(self):
        found = mock.Mock(return_value=[{'start': 0, 'end': 16000}])
        with mock.patch.dict('sys.modules', kienzledoku_vad_model=SimpleNamespace(get_speech_timestamps=found, np=mock.MagicMock())):
            speech_spans(PCM)
            self.assertEqual({}, found.call_args.kwargs)
            speech_spans(PCM, True, True)
            self.assertEqual(500, found.call_args.kwargs['min_silence_duration_ms'])
            self.assertEqual([{'start': 0, 'end': 16000}], speech_spans(PCM, False, True))
            self.assertEqual(2, found.call_count)

    def test_question_and_answer_are_sent_separately(self):
        seen = []

        def spans(pcm, enabled, multilingual, pause_ms):
            seen.append((enabled, multilingual))
            return [{'start': 0, 'end': 8000}, {'start': 8000, 'end': 16000}] if multilingual else [{'start': 0, 'end': 16000}]
        for multilingual, calls in ((False, 1), (True, 2)):
            with mock.patch('kienzledoku_vad.speech_spans', side_effect=spans), \
                    mock.patch.object(asr, 'transcribe_final_block_http', return_value={'text': 'Probe', 'multilingual': True}) as request:
                asyncio.run(asr.transcribe_vad_block(self.args(multilingual), 'http://127.0.0.1:8179', PCM, self.job, 0))
            self.assertEqual(calls, request.call_count)
        self.assertEqual([(False, False), (False, True)], seen)

    def run_block(self, multilingual, reply):
        events = []
        stats = {'completed': 0, 'failed': 0, 'asr_client_seconds_sum': 0, 'asr_server_seconds_sum': 0}
        audio = SimpleNamespace(working_bytes=lambda start, end: PCM)

        async def run():
            queue = asyncio.Queue()
            await queue.put(dict(self.job))
            await queue.put(None)
            await asr.asr_worker(self.args(multilingual, events), audio, queue, [], stats)
        with mock.patch.object(asr, 'transcribe_final_block_http', return_value=reply) as request:
            asyncio.run(run())
        self.assertEqual((1, 0), (stats['completed'], stats['failed']))
        return request.call_args.args[-1], [event['type'] for event in events]

    def test_block_uses_switch_and_reports_older_server(self):
        self.assertEqual((False, ['final_block']), self.run_block(False, {'text': 'Probe'}))
        self.assertEqual((True, ['final_block']), self.run_block(True, {'text': 'Probe', 'multilingual': True}))
        self.assertEqual((True, ['final_block', 'multilingual_unsupported']), self.run_block(True, {'text': 'Probe'}))

    def test_hint_for_older_server(self):
        with tempfile.TemporaryDirectory() as directory:
            manager = speech.SpeechRecognitionManager(directory)
            manager._handle_event({'type': 'multilingual_unsupported', 'block_id': 1})
            self.assertIn('Server aktualisieren', manager.message)

    def test_setting_is_off_by_default_persistent_and_validated(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory, 'config.toml')
            config.save(config.defaults(), path)
            manager = speech.SpeechRecognitionManager(directory, config_path=str(path))
            self.assertIs(False, manager.snapshot()['multilingual'])
            manager.multilingual_prompt = 'Übersetzen'
            manager.set_multilingual(True)
            self.assertTrue(manager.snapshot()['multilingual'])
            fresh = speech.SpeechRecognitionManager(directory, config_path=str(path))
            self.assertIs(False, fresh.snapshot()['multilingual'])
            before = path.read_bytes()
            with self.assertRaises(ValueError):
                manager.set_multilingual(1)
            self.assertEqual(before, path.read_bytes())

    def test_window_default_prompt_selection_and_old_server(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory, 'config.toml')
            cfg = config.defaults()
            cfg['record']['multilingual'] = True
            config.save(cfg, path)
            manager = speech.SpeechRecognitionManager(directory, config_path=str(path))
            settings = dict(fields=['anamnese'], prompt='Normal', prompt_template='Normal')
            manager.commander = mock.Mock()
            manager.commander.documentation_settings.return_value = settings
            manager.load_documentation_settings()
            self.assertFalse(manager.snapshot()['multilingual'])
            with self.assertRaises(ValueError):
                manager.set_multilingual(True)
            fresh = speech.SpeechRecognitionManager(directory, config_path=str(path))
            fresh.commander = mock.Mock()
            fresh.commander.documentation_settings.return_value = dict(settings, multilingual_prompt='Extra')
            fresh.load_documentation_settings()
            self.assertEqual(fresh.snapshot()['active_prompt'], 'Extra')
            fresh.quality_profiles = [dict(id='@small')]
            fresh.commander.extract.return_value = (dict(anamnese='Test'), dict(
                notice='', requested_quality='@small', used_quality='@small'))
            fresh.set_multilingual(False)
            fresh._document_text('Test')
            self.assertNotIn('multilingual', fresh.commander.extract.call_args.kwargs)
            self.assertEqual(fresh.snapshot()['active_prompt'], 'Normal')
            fresh.set_multilingual(True)
            fresh._handle_event(dict(type='final_block', text='Hello', multilingual=True))
            fresh.set_multilingual(False)
            fresh._document_text('Hello. Guten Tag.', reanalysis=True)
            self.assertTrue(fresh.commander.extract.call_args.kwargs['multilingual'])
            self.assertTrue(fresh.commander.extract.call_args.kwargs['reanalysis'])
            self.assertEqual(fresh.snapshot()['active_prompt'], 'Extra')
            self.assertTrue(config.load(path)['record']['multilingual'])

    def test_separate_pauses_and_validation(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory, 'config.toml')
            config.save(config.defaults(), path)
            one = speech.SpeechRecognitionManager(directory, config_path=str(path))
            other = speech.SpeechRecognitionManager(directory, config_path=str(path))
            one.set_audio_controls(True, -50, 1800, 500)
            other.set_audio_controls(True, -50, 2000, 700)
            saved = config.load(path)['record']
            self.assertEqual((saved['vad_pause_ms'], saved['multilingual_pause_ms']), (1800, 700))
            before = path.read_bytes()
            for value in (True, 100, 550, 3100, '500'):
                with self.assertRaises(ValueError):
                    one.set_audio_controls(True, -50, value, 500)
            self.assertEqual(before, path.read_bytes())
        detect = mock.Mock(return_value=[])
        with mock.patch.dict('sys.modules', kienzledoku_vad_model=SimpleNamespace(
                get_speech_timestamps=detect, np=mock.MagicMock())):
            for multi, pause, kwargs in [(False, 2000, {}), (False, 1800, {'min_silence_duration_ms': 1800}),
                                         (True, 700, {'min_silence_duration_ms': 700, 'speech_pad_ms': 250})]:
                args = self.args(multi)
                args.audio_controls.update(True, -50, multi, pause if not multi else 2000, 700)
                asyncio.run(asr.transcribe_vad_block(args, 'synthetic', PCM, self.job, 0))
                self.assertEqual(detect.call_args.kwargs, kwargs)

    def test_configuration_from_1_9_2_stays_valid(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory, 'config.toml')
            config.save(config.defaults(), path)
            lines = [line for line in path.read_text(encoding='utf-8').splitlines() if 'multilingual' not in line and 'vad_pause_ms' not in line]
            path.write_text('\n'.join(lines) + '\n', encoding='utf-8')
            self.assertIs(False, config.load(path)['record']['multilingual'])


if __name__ == '__main__':
    unittest.main()
