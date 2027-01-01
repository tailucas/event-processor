#!/usr/bin/env python

import asyncio
from collections import OrderedDict, deque
from collections.abc import Iterable
from concurrent.futures import Future
from contextlib import nullcontext, suppress
from dataclasses import fields
from functools import wraps
from io import BytesIO
import os
from os import path
import resource
import threading
from threading import Thread
import time

import emoji
from fastapi import Depends, FastAPI, HTTPException, Request, Response, status
from fastapi.middleware.wsgi import WSGIMiddleware
from fastapi.responses import RedirectResponse
from flask import Flask, flash, redirect, render_template, request, url_for
from flask_compress import Compress
from flask_login import LoginManager, UserMixin, current_user, login_required, login_user, logout_user
from flask_sqlalchemy import SQLAlchemy
from httpx import ConnectError
from opentelemetry import metrics as otel_metrics
from opentelemetry import trace as otel_trace
from opentelemetry.metrics import Observation
from opentelemetry.trace import SpanKind, StatusCode
from pydantic import BaseModel, ConfigDict
from pylru import lrucache
from pytz import timezone
import requests
import schedule
from schedule import ScheduleValueError
import sentry_sdk
from sentry_sdk import capture_exception
from sentry_sdk.integrations.asyncio import AsyncioIntegration
from sentry_sdk.integrations.flask import FlaskIntegration
from sentry_sdk.integrations.logging import ignore_logger
from sentry_sdk.integrations.sys_exit import SysExitIntegration
from sentry_sdk.integrations.threading import ThreadingIntegration
from sqlalchemy import Boolean, Column, DateTime, Float, ForeignKey, Integer, String, Text, UniqueConstraint, event, or_
from sqlalchemy.ext.asyncio import AsyncEngine, AsyncSession, create_async_engine
from sqlalchemy.future import select
from sqlalchemy.orm import declarative_base, relationship, sessionmaker
from telegram import InputMediaPhoto, MessageEntity, Update
from telegram.constants import ChatAction, MediaGroupLimit, ParseMode
from telegram.error import NetworkError, RetryAfter, TimedOut
from telegram.ext import (
    Application as TelegramApp,
)
from telegram.ext import (
    CommandHandler as TelegramCommandHandler,
)
from telegram.ext import (
    ContextTypes as TelegramContextTypes,
)
from telegram.ext import (
    MessageHandler as TelegramMessageHandler,
)
from telegram.ext import (
    filters,
)
import uvicorn
import zmq
import zmq.asyncio
from zmq.asyncio import Poller
from zmq.error import Again, ZMQError

from app.backend import use_go_backend
from app.ring_report import format_ring_devices, split_message
from app.schedule_time import normalize_schedule_time
from app.snapshot_command import format_snapshot_result, select_cameras
from app.snapshot_window import DEFAULT_WINDOW_SECONDS, SnapshotWindows
from app.telegram_filter import include_image as include_image_message
from app.telemetry_filter import EXCLUDED_ROUTES, excluded_route
from tailucas_pylib import APP_NAME, DEVICE_NAME, app_config, log, threads
from tailucas_pylib.app import AppThread
from tailucas_pylib.creds import Creds
from tailucas_pylib.datetime import (
    make_iso_timestamp,
    make_timestamp,
    make_unix_timestamp,
)
from tailucas_pylib.device import Device
from tailucas_pylib.flags import is_flag_enabled
from tailucas_pylib.handler import exception_handler
from tailucas_pylib.health import HealthState
from tailucas_pylib.process import SignalHandler
from tailucas_pylib.rabbit import TracingZMQListener
from tailucas_pylib.threads import bye, die, thread_nanny
from tailucas_pylib.tracing import (
    carrier_from_message,
    extract_context,
    has_remote_parent,
    inject_into,
    split_zmq_message,
)
from tailucas_pylib.zmq import URL_WORKER_APP, Closable, try_close, zmq_socket, zmq_sockets, zmq_term

# Reduce Sentry noise
ignore_logger("telegram.ext.Updater")
ignore_logger("telegram.ext._updater")
ignore_logger("asyncio")


def otel_tracer():
    """Module-level tracer accessor; safe to call after tailucas_pylib's import-time provider setup."""
    return otel_trace.get_tracer(APP_NAME)


db_tablespace_path = app_config.get("sqlite", "tablespace_path")
db_tablespace = path.join(db_tablespace_path, f"{APP_NAME}.db")
db_timeout = app_config.getint("sqlite", "timeout_seconds", fallback=30)
dburl: str = f"sqlite+aiosqlite:///{db_tablespace}?timeout={db_timeout}"
engine: AsyncEngine = create_async_engine(dburl)
async_session: AsyncSession = sessionmaker(engine, expire_on_commit=False, class_=AsyncSession)
Base = declarative_base()


@event.listens_for(engine.sync_engine, "connect")
def set_sqlite_pragma_async(dbapi_connection, connection_record):
    cursor = dbapi_connection.cursor()
    cursor.execute("PRAGMA journal_mode=WAL")
    cursor.close()


async def get_db():
    async with async_session() as session:
        yield session


creds = None
sentry_dsn = None

user_tz = timezone(app_config.get("app", "user_tz"))
flask_app = Flask(APP_NAME)
flask_app.config["SQLALCHEMY_DATABASE_URI"] = f"sqlite:///{db_tablespace}"
flask_app.config["SQLALCHEMY_TRACK_MODIFICATIONS"] = False
flask_app.config["SQLALCHEMY_ENGINE_OPTIONS"] = {"connect_args": {"timeout": db_timeout}}
db = SQLAlchemy(app=flask_app, model_class=Base)
# set up flask application
flask_app.jinja_env.add_extension("jinja2.ext.loopcontrols")


def is_list(value):
    return isinstance(value, list)


flask_app.jinja_env.filters.update(
    {
        "is_list": is_list,
    }
)
flask_app.debug = app_config.getboolean("flask", "debug")

login_manager = LoginManager()
login_manager.login_view = "login"
login_manager.init_app(flask_app)

# enable compression
Compress().init_app(flask_app)
flask_ctx = flask_app.app_context()
flask_ctx.push()


@event.listens_for(db.engine, "connect")
def set_sqlite_pragma_sync(dbapi_connection, connection_record):
    cursor = dbapi_connection.cursor()
    cursor.execute("PRAGMA journal_mode=WAL")
    cursor.close()


# FastAPI's built-in telemetry spans every request; exclude the high-frequency
# internal routes so their traces do not drown the interesting ones. The policy
# lives in app.telemetry_filter (pure, unit tested).
api_app = FastAPI(telemetry={"exclude": excluded_route})
api_app.state.startup_complete = False
api_app.state.health_state = HealthState(started_at=time.monotonic())
api_app.mount("/admin", WSGIMiddleware(flask_app))
# One record at startup, not one per excluded request: the absent trace is
# intentional, and this is where an operator finds out why.
log.info(
    "FastAPI telemetry route exclusions active",
    extra={"excluded_routes": sorted(f"{method} {path}" for method, path in EXCLUDED_ROUTES)},
)

# Custom exception handler for validation errors
from fastapi.exceptions import RequestValidationError  # noqa: E402
from fastapi.responses import JSONResponse  # noqa: E402


@api_app.exception_handler(RequestValidationError)
async def validation_exception_handler(request: Request, exc: RequestValidationError):
    log.error("Request validation failed", extra={"url": str(request.url), "errors": exc.errors()})
    log.error("Request headers", extra={"headers": str(request.headers)})
    log.error("Request body", extra={"body": repr(await request.body())})
    return JSONResponse(
        status_code=422,
        content={"detail": exc.errors()},
    )


URL_WORKER_TELEGRAM_BOT = "inproc://telegram-bot"
URL_WORKER_AUTO_SCHEDULER = "inproc://auto-scheduler"

CONFIG_AUTO_SCHEDULER = "auto-scheduler"


# Process file-descriptor observability. Every ZMQ socket (even inproc://)
# consumes at least one FD in this process, and the container runs under a
# fixed RLIMIT_NOFILE, so tracking FD usage is how we diagnose EMFILE
# ("Too many open files") failures such as the one seen in api_device_info.

_api_worker_push: zmq.Socket[bytes] | None = None


def _open_fd_count() -> int:
    """Number of open file descriptors for this process (Linux /proc)."""
    try:
        return len(os.listdir("/proc/self/fd"))
    except OSError:
        return -1


def _fd_limit() -> int:
    """Current soft RLIMIT_NOFILE for this process, or -1 if unavailable."""
    try:
        return resource.getrlimit(resource.RLIMIT_NOFILE)[0]
    except (OSError, ValueError):
        return -1


def _api_worker_push_socket() -> zmq.Socket[bytes]:
    """Return a lazily-created, reused PUSH socket to the in-process event processor.

    The FastAPI event loop is the only thread that calls this, so the socket is
    never shared across threads (pyzmq sockets are not thread-safe). It is
    registered with pylib's live socket registry so shutdown closes it.
    """
    global _api_worker_push
    if _api_worker_push is None or _api_worker_push.closed:
        _api_worker_push = zmq_socket(socket_type=zmq.PUSH)
        _api_worker_push.connect(URL_WORKER_APP)
    return _api_worker_push


def _register_fd_gauges() -> None:
    """Export process FD usage and live ZMQ socket count as OTEL gauges."""
    try:
        meter = otel_metrics.get_meter(APP_NAME)

        def _observe_fds(_callback_options) -> Iterable[Observation]:
            yield Observation(_open_fd_count(), {"resource": "process"})

        meter.create_observable_gauge(
            name="process.open_fds",
            description="Number of open file descriptors in this process",
            unit="{fd}",
            callbacks=[_observe_fds],
        )

        def _observe_zmq_sockets(_callback_options) -> Iterable[Observation]:
            yield Observation(len(zmq_sockets), {"resource": "process"})

        meter.create_observable_gauge(
            name="process.open_zmq_sockets",
            description="Number of live ZMQ sockets in this process",
            unit="{socket}",
            callbacks=[_observe_zmq_sockets],
        )
    except Exception:
        log.debug("Cannot register FD gauges", exc_info=True)


class GeneralConfig(Base):
    __tablename__ = "general_config"
    id = Column(Integer, primary_key=True)
    config_key = Column(String(50), index=True)
    config_value = Column(Text)

    def __init__(self, config_key, config_value):
        self.config_key = config_key
        self.config_value = config_value


class Heartbeat(Base):
    __tablename__ = "heartbeat"
    id = Column(Integer, primary_key=True)
    dt = Column(DateTime)
    ts = Column(Float)

    def __init__(self, dt, ts):
        self.dt = dt
        self.ts = ts


class EventLog(Base):
    __tablename__ = "event_log"
    id = Column(Integer, primary_key=True)
    input_device = Column(String(100), index=True)
    output_device = Column(String(100), index=True)
    timestamp = Column(DateTime, index=True)

    def __init__(self, input_device, output_device, timestamp):
        self.input_device = input_device
        self.output_device = output_device
        self.timestamp = timestamp


class InputConfig(Base):
    __tablename__ = "input_config"
    id = Column(Integer, primary_key=True, autoincrement=True)
    device_key = Column(String(50), unique=True, index=True, nullable=False)
    device_type = Column(String(100), nullable=False)
    device_label = Column(String(100))
    customized = Column(Boolean)
    auto_schedule = Column(Boolean)
    auto_schedule_enable = Column(String(5))
    auto_schedule_disable = Column(String(5))
    device_enabled = Column(Boolean)
    trigger_latch_duration = Column(Integer)
    multi_trigger_rate = Column(Integer)
    multi_trigger_interval = Column(Integer)
    activation_escalation = Column(Integer)
    group_name = Column(String(100), index=True)
    info_notify = Column(Boolean)
    links_il = relationship(
        "InputLink",
        backref="input_config",
        cascade="all, delete-orphan",
        lazy="dynamic",
    )
    links_ol = relationship(
        "OutputLink",
        backref="input_config",
        cascade="all, delete-orphan",
        lazy="dynamic",
    )
    links_mc = relationship(
        "MeterConfig",
        backref="input_config",
        cascade="all, delete-orphan",
        lazy="dynamic",
    )

    def __init__(
        self,
        device_key,
        device_type,
        device_label,
        customized,
        auto_schedule,
        auto_schedule_enable,
        auto_schedule_disable,
        device_enabled,
        trigger_latch_duration,
        multi_trigger_rate,
        multi_trigger_interval,
        activation_escalation,
        group_name,
        info_notify,
    ):
        self.device_key = device_key
        self.device_type = device_type
        self.device_label = device_label
        self.customized = customized
        self.auto_schedule = auto_schedule
        self.auto_schedule_enable = auto_schedule_enable
        self.auto_schedule_disable = auto_schedule_disable
        self.device_enabled = device_enabled
        self.trigger_latch_duration = trigger_latch_duration
        self.multi_trigger_rate = multi_trigger_rate
        self.multi_trigger_interval = multi_trigger_interval
        self.activation_escalation = activation_escalation
        self.group_name = group_name
        self.info_notify = info_notify

    def as_dict(self):
        return {c.name: getattr(self, c.name) for c in self.__table__.columns}

    def __str__(self):
        if self.device_label:
            return self.device_label
        return self.device_key


class MeterConfig(Base):
    __tablename__ = "meter_config"
    id = Column(Integer, primary_key=True, autoincrement=True)
    input_device_id = Column(Integer, ForeignKey("input_config.id"), index=True, nullable=False)
    meter_value = Column(Integer, default=0, nullable=False)
    register_value = Column(Integer, default=0, nullable=False)
    meter_reading = Column(String, default="0", nullable=False)
    meter_iot_topic = Column(String(100), nullable=False)
    meter_low_limit = Column(Integer)
    meter_high_limit = Column(Integer)
    meter_reset_value = Column(Integer)
    meter_reset_additive = Column(Boolean)
    meter_reading_unit = Column(String(10))
    meter_reading_unit_factor = Column(Integer)
    meter_reading_unit_precision = Column(Integer)

    def __init__(
        self,
        input_device_id,
        meter_iot_topic,
        meter_low_limit,
        meter_high_limit,
        meter_reset_value,
        meter_reset_additive,
        meter_reading_unit,
        meter_reading_unit_factor,
        meter_reading_unit_precision,
    ):
        self.input_device_id = input_device_id
        self.meter_iot_topic = meter_iot_topic
        self.meter_low_limit = meter_low_limit
        self.meter_high_limit = meter_high_limit
        self.meter_reset_value = meter_reset_value
        self.meter_reset_additive = meter_reset_additive
        self.meter_reading_unit = meter_reading_unit
        self.meter_reading_unit_factor = meter_reading_unit_factor
        self.meter_reading_unit_precision = meter_reading_unit_precision

    def as_dict(self):
        return {c.name: getattr(self, c.name) for c in self.__table__.columns}


class OutputConfig(Base):
    __tablename__ = "output_config"
    id = Column(Integer, primary_key=True, autoincrement=True)
    device_key = Column(String(50), unique=True, index=True, nullable=False)
    device_type = Column(String(100), nullable=False)
    device_label = Column(String(100))
    device_params = Column(Text)
    trigger_topic = Column(String(100))
    trigger_interval = Column(Integer)
    device_enabled = Column(Boolean)
    auto_schedule = Column(Boolean)
    auto_schedule_enable = Column(String(5))
    auto_schedule_disable = Column(String(5))
    links = relationship(
        "OutputLink",
        backref="output_config",
        cascade="all, delete-orphan",
        lazy="dynamic",
    )

    def __init__(
        self,
        device_key,
        device_type,
        device_label,
        device_params,
        trigger_topic,
        trigger_interval,
        device_enabled,
        auto_schedule,
        auto_schedule_enable,
        auto_schedule_disable,
    ):
        self.device_key = device_key
        self.device_type = device_type
        self.device_label = device_label
        self.device_params = device_params
        self.trigger_topic = trigger_topic
        self.trigger_interval = trigger_interval
        self.device_enabled = device_enabled
        self.auto_schedule = auto_schedule
        self.auto_schedule_enable = auto_schedule_enable
        self.auto_schedule_disable = auto_schedule_disable

    def as_dict(self):
        return {c.name: getattr(self, c.name) for c in self.__table__.columns}

    def __str__(self):
        if self.device_label:
            return self.device_label
        return self.device_key


class InputLink(Base):
    __tablename__ = "input_link"
    id = Column(Integer, primary_key=True, autoincrement=True)
    input_device_id = Column(Integer, ForeignKey("input_config.id"), index=True, nullable=False)
    linked_device_id = Column(Integer, nullable=False)
    UniqueConstraint("input_device_id", "linked_device_id", name="unique_link")

    def __init__(self, input_device_id, linked_device_id):
        self.input_device_id = input_device_id
        self.linked_device_id = linked_device_id

    def as_dict(self):
        return {c.name: getattr(self, c.name) for c in self.__table__.columns}


class OutputLink(Base):
    __tablename__ = "output_link"
    id = Column(Integer, primary_key=True, autoincrement=True)
    input_device_id = Column(Integer, ForeignKey("input_config.id"), index=True, nullable=False)
    output_device_id = Column(Integer, ForeignKey("output_config.id"), nullable=False)
    UniqueConstraint("input_device_id", "output_device_id", name="unique_link")

    def __init__(self, input_device_id, output_device_id):
        self.input_device_id = input_device_id
        self.output_device_id = output_device_id

    def as_dict(self):
        return {c.name: getattr(self, c.name) for c in self.__table__.columns}


class InputConfigWrapper:
    def __init__(self):
        self._input_config = None
        self._device_label = None
        self._device_type = None
        self._device_enabled = False

    @property
    def id(self):
        if isinstance(self._input_config, InputConfig):
            return self._input_config.id
        return None

    @property
    def device_label(self):
        if isinstance(self._input_config, InputConfig):
            return self._input_config.device_label
        return self._device_label

    @property
    def device_type(self):
        if isinstance(self._input_config, InputConfig):
            return self._input_config.device_type
        return self._device_type

    @property
    def device_enabled(self):
        if isinstance(self._input_config, InputConfig):
            return self._input_config.device_enabled
        return self._device_enabled

    @device_enabled.setter
    def device_enabled(self, enabled):
        # sync the facade
        self._device_enabled = enabled
        if isinstance(self._input_config, InputConfig):
            self._input_config.device_enabled = enabled
        else:
            for input_config in self._input_config:
                input_config.device_enabled = enabled

    @property
    def input_config(self):
        return self._input_config

    @input_config.setter
    def input_config(self, input_config):
        if input_config.group_name:
            self._device_label = input_config.group_name
            self._device_type = "group"
            # enable group if any input is enable
            if input_config.device_enabled is not None:
                self._device_enabled |= input_config.device_enabled
            if self._input_config is None:
                self._input_config = list()
            self._input_config.append(input_config)
        else:
            self._input_config = input_config


class InputConfigCollection:
    def __init__(self):
        self._input_configs = dict()

    @property
    def input_config(self):
        return self._input_configs

    @input_config.setter
    def input_config(self, input_config):
        input_device_key = input_config.device_key
        if input_config.group_name:
            input_device_key = input_config.group_name
        ic_wrapper = None
        if input_device_key not in self._input_configs:
            ic_wrapper = InputConfigWrapper()
            self._input_configs[input_device_key] = ic_wrapper
        else:
            ic_wrapper = self._input_configs[input_device_key]
        ic_wrapper.input_config = input_config


def update_meter_config(input_device_key, meter_config, register_value, meter_value=None):
    if register_value < 0:
        log.debug(
            "Resetting negative meter register value to 0",
            extra={"device_key": input_device_key, "register_value": register_value},
        )
        register_value = 0
    meter_reading_unit = " " + meter_config.meter_reading_unit
    if meter_config.meter_reading_unit_factor is None:
        meter_config.meter_reading_unit_factor = 1
    if meter_config.meter_reading_unit_precision is None:
        meter_config.meter_reading_unit_precision = 0
    number_format_string = "{:." + str(meter_config.meter_reading_unit_precision) + "f}"
    # create normalized values
    normalized_register_value = int(register_value) / float(meter_config.meter_reading_unit_factor)
    # update DB
    if meter_value:
        meter_config.meter_value = meter_value
    meter_config.register_value = register_value
    meter_config.meter_reading = number_format_string.format(normalized_register_value) + meter_reading_unit
    db.session.add(meter_config)
    db.session.commit()
    return normalized_register_value


@api_app.get("/", response_class=RedirectResponse)
async def api_root():
    return "/admin/"


@api_app.get("/api/ping")
async def api_ping():
    return "OK"


@api_app.get("/api/running")
async def api_running(request: Request):
    return request.app.state.startup_complete


@api_app.get("/healthz")
async def healthz(request: Request, response: Response):
    snapshot = request.app.state.health_state.snapshot()
    response.status_code = 200 if snapshot["ready"] and snapshot["healthy"] else 503
    return snapshot


@api_app.get("/livez")
async def livez():
    return {"status": "ok"}


@api_app.get("/readyz")
async def readyz(request: Request, response: Response):
    snapshot = request.app.state.health_state.snapshot()
    response.status_code = 200 if snapshot["ready"] else 503
    return snapshot


class DeviceInfo(BaseModel):
    model_config = ConfigDict(extra="ignore")

    device_key: str
    device_label: str | None = None
    device_type: str | None = None
    group_name: str | None = None
    location: str | None = None
    is_input: bool
    is_output: bool


# Producer-side queue health for the in-process event processor.
#
# URL_WORKER_APP is a many-producer/single-consumer PUSH/PULL fan-in. This
# endpoint is the only producer that enqueues without blocking, so a failed
# send is the earliest evidence the single PULL consumer (EventProcessor) is not
# draining; every other producer blocks and applies back pressure instead. These
# counters and timestamps let one drop record answer "how many, for how long, and
# is the consumer still alive" instead of repeating an unqualified warning.
_device_info_drop_count = 0
_device_info_drop_streak_start: float | None = None
_device_info_last_forwarded: float | None = None
_event_processor_last_event: float | None = None
_device_info_drop_counter: otel_metrics.Counter | None = None


def _event_processor_lag_seconds() -> float | None:
    """Age in seconds of the last event the EventProcessor consumer dequeued."""
    if _event_processor_last_event is None:
        return None
    return round(time.monotonic() - _event_processor_last_event, 3)


def _device_info_drop_metric() -> otel_metrics.Counter | None:
    """Lazily-created drop counter; created on first use so it binds after the provider is registered."""
    global _device_info_drop_counter
    if _device_info_drop_counter is None:
        try:
            _device_info_drop_counter = otel_metrics.get_meter(APP_NAME).create_counter(
                name="event_processor.device_info.dropped",
                description="Device info messages dropped before reaching the event processor",
                unit="{message}",
            )
        except Exception:
            log.debug("Cannot create device info drop counter", exc_info=True)
            return None
    return _device_info_drop_counter


def _mark_device_info_forwarded() -> None:
    """Record that a device info message was enqueued, ending any drop streak."""
    global _device_info_last_forwarded, _device_info_drop_streak_start
    _device_info_last_forwarded = time.monotonic()
    _device_info_drop_streak_start = None


def _record_device_info_drop(di: DeviceInfo, dropped_directions: list[str], reason: str) -> dict:
    """Count a dropped device info message and build its log fields.

    The aggregate count and the queue-full duration are what separate a
    momentary burst (small count, short duration) from a stalled consumer
    (monotonic growth, growing consumer lag).
    """
    global _device_info_drop_count, _device_info_drop_streak_start
    now = time.monotonic()
    _device_info_drop_count += 1
    if _device_info_drop_streak_start is None:
        _device_info_drop_streak_start = now
    fields = {
        "queue": URL_WORKER_APP,
        "reason": reason,
        "send_failed_for": "+".join(dropped_directions),
        "device_key": di.device_key,
        "device_label": di.device_label,
        "device_type": di.device_type,
        "is_input": di.is_input,
        "is_output": di.is_output,
        "drop_count_total": _device_info_drop_count,
        "queue_full_seconds": round(now - _device_info_drop_streak_start, 3),
        "consumer_lag_seconds": _event_processor_lag_seconds(),
        "open_fds": _open_fd_count(),
        "fd_limit": _fd_limit(),
        "open_zmq_sockets": len(zmq_sockets),
    }
    if _device_info_last_forwarded is not None:
        fields["seconds_since_last_forwarded"] = round(now - _device_info_last_forwarded, 3)
    metric = _device_info_drop_metric()
    if metric is not None:
        for direction in dropped_directions:
            metric.add(1, {"direction": direction, "reason": reason})
    return fields


@api_app.post("/api/device_info")
async def api_device_info(di: DeviceInfo):
    log.debug(
        "Device info request received",
        extra={"device_key": di.device_key, "is_input": di.is_input, "is_output": di.is_output},
    )
    dropped_directions: list[str] = []
    try:
        push_socket = _api_worker_push_socket()
        di_model = di.model_dump()
        if di.is_input:
            try:
                push_socket.send_pyobj({"device_info_input": di_model}, flags=zmq.NOBLOCK)
            except Again:
                dropped_directions.append("input")
        if di.is_output:
            try:
                push_socket.send_pyobj({"device_info_output": di_model}, flags=zmq.NOBLOCK)
            except Again:
                dropped_directions.append("output")
    except ZMQError as e:
        log.warning(
            "Cannot forward device info to event processor",
            extra=_record_device_info_drop(di=di, dropped_directions=["input", "output"], reason="socket_error"),
            exc_info=e,
        )
        return "OK"
    if dropped_directions:
        log.warning(
            "Device info dropped, event processor queue full",
            extra=_record_device_info_drop(di=di, dropped_directions=dropped_directions, reason="queue_full"),
        )
    else:
        _mark_device_info_forwarded()
    return "OK"


class SessionUser(BaseModel, UserMixin):
    id: str
    key: str
    name: str


active_users = dict()


def auth_enabled(func):
    @wraps(func)
    def decorated_view(*args, **kwargs):
        if is_flag_enabled("console-auth"):
            flask_app.config.pop("LOGIN_DISABLED", None)
        else:
            flask_app.config["LOGIN_DISABLED"] = True
        return func(*args, **kwargs)

    return decorated_view


def authz_required(resource):
    """Authorize the current request against a resource.

    The action follows the HTTP method: safe methods read, anything else updates.
    Use one decorator per route - stacking one per action runs every check on every
    request, and logs a separate skipped check for each when console login is
    disabled.
    """

    def authz_decorator(func):
        @wraps(func)
        def flask_wrapper(*args, **kwargs):
            action = "read" if request.method in ("GET", "HEAD", "OPTIONS") else "update"
            if flask_app.config.get("LOGIN_DISABLED"):
                log.debug(
                    "Login disabled, skipping authorization check",
                    extra={"action": action, "resource": resource},
                )
                return func(*args, **kwargs)
            user_details = "Unauthenticated user"
            user_fields = {"user_name": None, "user_key": None}
            flash_alert = "danger"
            permission_details = f"{action} {resource}"
            if current_user.is_authenticated:
                user_details = f"User {current_user.name} ({current_user.key})"
                user_fields = {"user_name": current_user.name, "user_key": current_user.key}
                log.debug("User is authenticated", extra=user_fields)
                # FIXME: no authorization provider is wired up, so every authenticated user is permitted
                permitted = True
                if permitted:
                    log.debug("User is authorized", extra={**user_fields, "action": action, "resource": resource})
                    return func(*args, **kwargs)
                else:
                    flash_alert = "warning"
            user_message = f"{user_details} is not authorized to {permission_details}."
            log.debug("User is not authorized", extra={**user_fields, "action": action, "resource": resource})
            flash(message=user_message, category=flash_alert)
            return redirect(url_for("index"))

        return flask_wrapper

    return authz_decorator


@flask_app.route("/login")
def login():
    return render_template("login.html")


@flask_app.route("/logout")
@login_required
def logout():
    logout_user()
    return redirect(url_for("index"))


@flask_app.route("/login", methods=["POST"])
def login_post():
    email = None
    try:
        email = request.form["user_email"]
        password = request.form.get("user_password")
        remember = bool(request.form.get("remember_user"))
        log.info("Login request received", extra={"user_email": email})
        if email == creds.get_creds("Users/user/email") and password == creds.get_creds("Users/user/creds"):
            # FIXME: actually support multiple users
            u = SessionUser(id=email, key=creds.get_creds("Users/user/key"), name=email)
            active_users[u.id] = u
            login_user(user=u, remember=remember)
            log_message = f"Login successful for {email}."
            log.info("Login successful", extra={"user_email": email})
            flash(message=log_message, category="success")
            return redirect(url_for("index"))
    except Exception:
        log.exception("Login failure.")
    log.info("Login failed", extra={"user_email": email})
    flash(message="Access Denied.", category="danger")
    return redirect(url_for("login"))


@login_manager.user_loader
def load_user(user_id):
    if user_id in active_users:
        active_user: SessionUser = active_users[user_id]
        log.info("User is an active user", extra={"user_name": active_user.name, "user_id": user_id})
        return active_user
    log.info("User is not an active user", extra={"user_id": user_id})
    return None


@flask_app.route("/debug-sentry")
def trigger_error():
    _ = 1 / 0


@flask_app.route("/logging")
def debug():
    log.setLevel(request.args.get("level"))
    return "OK"


@flask_app.errorhandler(500)
def internal_server_error(e):
    log.error("Internal server error", exc_info=e)
    last_event_id = capture_exception(error=e)
    log.debug("Sentry captured event", extra={"sentry_event_id": last_event_id})
    return render_template("error.html", sentry_event_id=last_event_id, sentry_dsn=sentry_dsn), 500


@flask_app.route("/", methods=["GET", "POST"])
def index():
    input_configs = InputConfig.query.order_by(InputConfig.device_key).all()
    inputs = InputConfigCollection()
    for input_config in input_configs:
        inputs.input_config = input_config
    if request.method == "POST":
        if "panic_button" in request.form:
            log.info("Panic button pressed.")
            with exception_handler(connect_url=URL_WORKER_APP, and_raise=False) as zmq_socket:
                active_devices = [
                    {
                        "device_key": "App Panic Button",
                        "device_label": "Panic Button",
                        "type": "Button",
                    }
                ]
                zmq_socket.send_pyobj(
                    {
                        DEVICE_NAME: {
                            "active_devices": active_devices,
                            "inputs": active_devices,
                        }
                    }
                )
        elif "meter_reset" in request.form:
            device_key = request.form["meter_reset"]
            input_cfg = InputConfig.query.filter_by(device_label=device_key).first()
            meter_cfg = MeterConfig.query.filter_by(input_device_id=input_cfg.id).first()
            reset_value = 0
            if meter_cfg.meter_reset_value:
                reset_value = meter_cfg.meter_reset_value
            # override with the prompt value if specified
            if "prompt_val" in request.form:
                with suppress(ValueError):
                    reset_value = int(request.form["prompt_val"])
            # pylint: disable=unused-variable
            if meter_cfg.meter_reset_additive:
                iot_message = {"adjust_register": reset_value}
                meter_register = meter_cfg.register_value
                meter_register += reset_value
                # override the reset value
                reset_value = meter_register
            else:
                iot_message = {"set_register": reset_value}
            # update the in memory model
            update_meter_config(
                input_device_key=device_key,
                meter_config=meter_cfg,
                register_value=reset_value,
            )
            # send IoT message
            # FIXME
            log.warning("No handler to send IOT message", extra={"iot_message": iot_message})
        elif "device_key" in request.form:
            device_key = request.form["device_key"]
            input_cfg = inputs.input_config[device_key]
            input_enabled = input_cfg.device_enabled
            # null or false => disabled
            input_enabled = not input_enabled
            input_cfg.device_enabled = input_enabled
            # dereference and unwrap
            input_cfgs = list()
            unwrapped_inputs = input_cfg.input_config
            if isinstance(unwrapped_inputs, InputConfig):
                input_cfgs.append(unwrapped_inputs)
            elif isinstance(unwrapped_inputs, list):
                # collect grouped inputs
                input_cfgs.extend(unwrapped_inputs)
            # toggle all real inputs
            for input_cfg in input_cfgs:
                log.info(
                    "Input device state changed",
                    extra={
                        "device_key": input_cfg.device_key,
                        "group_name": input_cfg.group_name,
                        "enabled": input_cfg.device_enabled,
                    },
                )
                db.session.add(input_cfg)
            db.session.commit()
            for input_cfg in input_cfgs:
                invalidate_remote_config(device_key=input_cfg.device_key)
        else:
            log.error("No action associated with this request", extra={"form": dict(request.form)})
    meters = dict()
    meter_configs = MeterConfig.query.all()
    for meter_config in meter_configs:
        meters[meter_config.input_device_id] = meter_config
    render_timestamp = make_iso_timestamp(timestamp=None, as_tz=user_tz)
    username = None
    if current_user.is_authenticated:
        username = current_user.name
    return render_template(
        "index.html",
        inputs=inputs.input_config,
        meters=meters,
        server_context=DEVICE_NAME,
        render_timestamp=render_timestamp,
        healthchecks_badges=app_config.get("app", "healthchecks_badges").split(","),
        username=username,
    )


@flask_app.route("/metrics", methods=["GET", "POST"])
def show_metrics():
    return redirect(creds.get_creds("Grafana/dashboard/URL"), code=302)


@flask_app.route("/event_log", methods=["GET", "POST"])
def event_log():
    events = {}
    if request.method == "GET":
        events = EventLog.query.order_by(EventLog.timestamp.desc()).limit(100).all()
    return render_template("event_log.html", events=events)


@flask_app.route("/config", methods=["GET", "POST"])
@auth_enabled
@login_required
@authz_required(resource="Configuration")
def show_config():
    saved_device_id = None
    if request.method == "POST":
        if "device_id" in request.form:
            saved_device_id = request.form["device_id"]
            device_config = InputConfig.query.filter_by(device_key=saved_device_id).first()
            if device_config is None:
                device_config = OutputConfig.query.filter_by(device_key=saved_device_id).first()
            # sync up the device model for page load
            auto_schedule_enabled = bool(request.form.get("auto_schedule"))
            try:
                # a blank time means "no transition at this time", not an error
                auto_schedule_enable = normalize_schedule_time(request.form["auto_schedule_enable"])
                auto_schedule_disable = normalize_schedule_time(request.form["auto_schedule_disable"])
            except ValueError:
                log.warning(
                    "Rejected invalid auto-schedule times",
                    extra={
                        "device_key": saved_device_id,
                        "enable_at": request.form["auto_schedule_enable"],
                        "disable_at": request.form["auto_schedule_disable"],
                    },
                )
                flash(
                    message="Schedule times must be 24-hour HH:MM; leave a time blank to skip that transition.",
                    category="danger",
                )
                # keep what is stored; the page re-renders it for correction
                auto_schedule_enable = device_config.auto_schedule_enable
                auto_schedule_disable = device_config.auto_schedule_disable
            log.info(
                "Saving auto-schedule configuration",
                extra={
                    "device_key": saved_device_id,
                    "auto_schedule": auto_schedule_enabled,
                    "enable_at": auto_schedule_enable,
                    "disable_at": auto_schedule_disable,
                },
            )
            device_config.auto_schedule = auto_schedule_enabled
            device_config.auto_schedule_enable = auto_schedule_enable
            device_config.auto_schedule_disable = auto_schedule_disable
            db.session.add(device_config)
            db.session.commit()
            # invalidate remote cache
            invalidate_remote_config(device_key=device_config.device_key)
            # open IPC
            with exception_handler(connect_url=URL_WORKER_AUTO_SCHEDULER, and_raise=False) as zmq_socket:
                zmq_socket.send_pyobj(
                    (
                        device_config.device_key,
                        str(device_config),
                        device_config.auto_schedule,
                        device_config.auto_schedule_enable,
                        device_config.auto_schedule_disable,
                    )
                )
        if "general_config" in request.form:
            autoscheduler_enabled = bool(request.form.get("autoscheduler_enabled"))
            config = GeneralConfig.query.filter_by(config_key=CONFIG_AUTO_SCHEDULER).first()
            if config is None:
                config = GeneralConfig(config_key=CONFIG_AUTO_SCHEDULER, config_value=autoscheduler_enabled)
            else:
                config.config_value = autoscheduler_enabled
            db.session.add(config)
            db.session.commit()
    devices = []
    devices.extend(InputConfig.query.order_by(InputConfig.device_key).all())
    devices.extend(OutputConfig.query.order_by(OutputConfig.device_key).all())
    config_autoscheduler = GeneralConfig.query.filter_by(config_key=CONFIG_AUTO_SCHEDULER).first()
    config_autoscheduler_enabled = False
    if config_autoscheduler:
        config_autoscheduler_enabled = bool(int(config_autoscheduler.config_value))
    InputConfig.query.filter_by(id=saved_device_id).first()
    return render_template(
        "config.html",
        devices=devices,
        saved_device_id=saved_device_id,
        config_autoscheduler_enabled=config_autoscheduler_enabled,
        tz_name=str(user_tz),
    )


@api_app.get("/api/input_configs")
async def api_input_configs(device_key: str, adb: AsyncSession = Depends(get_db)):
    log.debug("Async get input config", extra={"device_key": device_key})
    result = await adb.execute(select(InputConfig).where(InputConfig.device_key == device_key))
    config = result.scalars().one_or_none()
    if config:
        return config.as_dict()
    else:
        raise HTTPException(
            status_code=status.HTTP_404_NOT_FOUND,
            detail=f"No input configuration found for {device_key}",
        )


@api_app.get("/api/input_config")
async def api_input_config(device_key: str | None = None) -> list[dict]:
    with flask_app.app_context():
        configs = []
        if device_key:
            db_config = InputConfig.query.filter_by(device_key=device_key).first()
            if db_config:
                configs.append(db_config.as_dict())
        else:
            db_configs = InputConfig.query.all()
            for db_config in db_configs:
                configs.append(db_config.as_dict())
        if len(configs) == 0:
            raise HTTPException(
                status_code=status.HTTP_404_NOT_FOUND,
                detail=f"No input configuration found for {device_key}",
            )
        return configs


@api_app.get("/api/meter_config")
async def api_meter_config(device_key: str) -> list[dict]:
    with flask_app.app_context():
        configs = []
        db_input_config = InputConfig.query.filter_by(device_label=device_key).first()
        if db_input_config:
            db_meter_config = MeterConfig.query.filter_by(input_device_id=db_input_config.id).first()
            if db_meter_config:
                configs.append(db_meter_config.as_dict())
        if len(configs) == 0:
            raise HTTPException(
                status_code=status.HTTP_404_NOT_FOUND,
                detail=f"No meter configuration found for {device_key}",
            )
        return configs


@flask_app.route("/input_config", methods=["GET", "POST"])
@auth_enabled
@login_required
@authz_required(resource="Configuration")
def input_config():
    saved_device_id = None
    if request.method == "POST":
        saved_device_id = int(request.form["device_id"])
        input_cfg = InputConfig.query.filter_by(id=saved_device_id).first()
        meter_cfg = None
        if input_cfg.device_type == "meter":
            meter_cfg = MeterConfig.query.filter_by(input_device_id=input_cfg.id).first()
        customized = False
        if "group_name" in request.form:
            group_name = request.form["group_name"].strip()
            if len(group_name) > 0:
                input_cfg.group_name = group_name
                customized = True
            else:
                input_cfg.group_name = None
        if input_cfg.device_key in request.form.getlist("info_notify"):
            input_cfg.info_notify = True
            customized = True
        else:
            input_cfg.info_notify = None
        if len(request.form["trigger_latch_duration"]) > 0:
            input_cfg.trigger_latch_duration = int(request.form["trigger_latch_duration"])
            customized = True
        else:
            input_cfg.trigger_latch_duration = None
        if len(request.form["multi_trigger_rate"]) > 0:
            input_cfg.multi_trigger_rate = int(request.form["multi_trigger_rate"])
            customized = True
        else:
            input_cfg.multi_trigger_rate = None
        if len(request.form["multi_trigger_interval"]) > 0:
            input_cfg.multi_trigger_interval = int(request.form["multi_trigger_interval"])
            customized = True
        else:
            input_cfg.multi_trigger_interval = None
        if len(request.form["activation_escalation"]) > 0:
            input_cfg.activation_escalation = int(request.form["activation_escalation"])
            customized = True
        else:
            input_cfg.activation_escalation = None
        if meter_cfg:
            if request.form.get("meter_low_limit", None) and len(request.form["meter_low_limit"]) > 0:
                meter_cfg.meter_low_limit = int(request.form["meter_low_limit"])
                customized = True
            else:
                meter_cfg.meter_low_limit = None
            if request.form.get("meter_high_limit", None) and len(request.form["meter_high_limit"]) > 0:
                meter_cfg.meter_high_limit = int(request.form["meter_high_limit"])
                customized = True
            else:
                meter_cfg.meter_high_limit = None
            if request.form.get("meter_reset_value", None) and len(request.form["meter_reset_value"]) > 0:
                meter_cfg.meter_reset_value = int(request.form["meter_reset_value"])
                customized = True
            else:
                meter_cfg.meter_reset_value = None
            if input_cfg.device_key in request.form.getlist("meter_reset_additive"):
                meter_cfg.meter_reset_additive = True
                customized = True
            else:
                meter_cfg.meter_reset_additive = None
            if request.form.get("meter_iot_topic", None) and len(request.form["meter_iot_topic"].strip()) > 0:
                meter_cfg.meter_iot_topic = request.form["meter_iot_topic"].strip()
                customized = True
            else:
                meter_cfg.meter_iot_topic = None
            if request.form.get("meter_reading_unit", None) and len(request.form["meter_reading_unit"].strip()) > 0:
                meter_cfg.meter_reading_unit = request.form["meter_reading_unit"].strip()
                customized = True
            else:
                meter_cfg.meter_reading_unit = None
            if (
                request.form.get("meter_reading_unit_factor", None)
                and len(request.form["meter_reading_unit_factor"]) > 0
            ):
                meter_reading_unit_factor = int(request.form["meter_reading_unit_factor"])
                if 1 <= meter_reading_unit_factor <= 1000000000 and (meter_reading_unit_factor % 10 == 0):
                    meter_cfg.meter_reading_unit_factor = meter_reading_unit_factor
                    customized = True
            else:
                meter_cfg.meter_reading_unit_factor = None
            if (
                request.form.get("meter_reading_unit_precision", None)
                and len(request.form["meter_reading_unit_precision"]) > 0
            ):
                meter_reading_unit_precision = int(request.form["meter_reading_unit_precision"])
                if 1 <= meter_reading_unit_precision <= 9:
                    meter_cfg.meter_reading_unit_precision = meter_reading_unit_precision
                    customized = True
            else:
                meter_cfg.meter_reading_unit_precision = None
        input_cfg.customized = customized
        db.session.add(input_cfg)
        if meter_cfg:
            db.session.add(meter_cfg)
        db.session.commit()
        # invalidate remote cache
        invalidate_remote_config(device_key=input_cfg.device_key)
    inputs = InputConfig.query.order_by(InputConfig.device_key).all()
    meters = dict()
    meter_configs = MeterConfig.query.all()
    for meter_config in meter_configs:
        meters[meter_config.input_device_id] = meter_config
    return render_template(
        "input_config.html",
        inputs=inputs,
        meters=meters,
        saved_device_id=saved_device_id,
    )


@flask_app.route("/input_link", methods=["GET", "POST"])
@auth_enabled
@login_required
@authz_required(resource="Configuration")
def input_link():
    saved_device_id = None
    if request.method == "POST":
        saved_device_id = int(request.form["device_id"])
        # remove existing links for this device
        links = InputLink.query.filter_by(input_device_id=saved_device_id).all()
        for link in links:
            db.session.delete(link)
        db.session.commit()
        # set new links
        for linked_id in request.form.getlist("linked_device_id"):
            db.session.add(InputLink(input_device_id=saved_device_id, linked_device_id=linked_id))
        # save the changes
        db.session.commit()
        # invalidate remote cache
        db_input_config = InputConfig.query.filter_by(id=saved_device_id).first()
        invalidate_remote_config(device_key=db_input_config.device_key)
    input_links = (
        InputConfig.query.add_entity(InputLink)
        .join(InputLink, InputConfig.id == InputLink.input_device_id, isouter=True)
        .order_by(InputConfig.device_key)
        .all()
    )
    inputs = OrderedDict()
    links = dict()
    for input, link in input_links:
        if input.id not in inputs:
            inputs[input.id] = input
        if link:
            if link.input_device_id not in links:
                links[link.input_device_id] = list()
            links[link.input_device_id].append(link.linked_device_id)
    return render_template(
        "input_link.html",
        inputs=inputs.values(),
        links=links,
        saved_device_id=saved_device_id,
    )


@api_app.get("/api/output_link")
async def api_output_link(device_key: str) -> list[dict]:
    with flask_app.app_context():
        configs = []
        db_input_config = InputConfig.query.filter_by(device_key=device_key).first()
        if db_input_config:
            db_output_links = OutputLink.query.filter_by(input_device_id=db_input_config.id).all()
            for db_output_link in db_output_links:
                db_output_config = OutputConfig.query.filter_by(id=db_output_link.output_device_id).first()
                configs.append(db_output_config.as_dict())
        if len(configs) == 0:
            raise HTTPException(
                status_code=status.HTTP_404_NOT_FOUND,
                detail=f"No output link configuration found for {device_key}",
            )
        return configs


@flask_app.route("/output_link", methods=["GET", "POST"])
@auth_enabled
@login_required
@authz_required(resource="Configuration")
def output_link():
    saved_device_id = None
    if request.method == "POST":
        saved_device_id = int(request.form["device_id"])
        # remove existing links for this device
        links = OutputLink.query.filter_by(input_device_id=saved_device_id).all()
        for link in links:
            db.session.delete(link)
        db.session.commit()
        # set new links
        for output_device_id in request.form.getlist("linked_device_id"):
            db.session.add(OutputLink(input_device_id=saved_device_id, output_device_id=output_device_id))
        # save the changes
        db.session.commit()
        # invalidate remote cache
        db_input_config = InputConfig.query.filter_by(id=saved_device_id).first()
        invalidate_remote_config(device_key=db_input_config.device_key)
    output_links = (
        InputConfig.query.add_entity(OutputLink)
        .join(OutputLink, InputConfig.id == OutputLink.input_device_id, isouter=True)
        .order_by(InputConfig.device_key)
        .all()
    )
    inputs = OrderedDict()
    outputs = OutputConfig.query.order_by(OutputConfig.device_key).all()
    links = dict()
    for input, link in output_links:
        if input.id not in inputs:
            inputs[input.id] = input
        if link:
            if link.input_device_id not in links:
                links[link.input_device_id] = list()
            links[link.input_device_id].append(link.output_device_id)
    return render_template(
        "output_link.html",
        inputs=inputs.values(),
        outputs=outputs,
        links=links,
        saved_device_id=saved_device_id,
    )


@api_app.get("/api/output_config")
async def api_output_config(device_key: str | None = None) -> list[dict]:
    with flask_app.app_context():
        configs = []
        if device_key:
            db_config = OutputConfig.query.filter_by(device_key=device_key).first()
            if db_config:
                configs.append(db_config.as_dict())
        else:
            db_configs = OutputConfig.query.all()
            for db_config in db_configs:
                configs.append(db_config.as_dict())
        if len(configs) == 0:
            raise HTTPException(
                status_code=status.HTTP_404_NOT_FOUND,
                detail=f"No output configuration found for {device_key}",
            )
        return configs


@flask_app.route("/output_config", methods=["GET", "POST"])
@auth_enabled
@login_required
@authz_required(resource="Configuration")
def output_config():
    saved_device_id = None
    if request.method == "POST":
        saved_device_id = int(request.form["device_id"])
        output_config = OutputConfig.query.filter_by(id=saved_device_id).first()
        device_params = request.form["device_params"].strip()
        if len(device_params) > 0:
            output_config.device_params = device_params
        else:
            output_config.device_params = None
        trigger_topic = request.form["trigger_topic"].strip()
        if len(trigger_topic) > 0:
            output_config.trigger_topic = trigger_topic
        else:
            output_config.trigger_topic = None
        if len(request.form["trigger_interval"]) > 0:
            output_config.trigger_interval = int(request.form["trigger_interval"])
        else:
            output_config.trigger_interval = None
        if output_config.device_key in request.form.getlist("device_enabled"):
            output_config.device_enabled = True
        else:
            output_config.device_enabled = None
        db.session.add(output_config)
        db.session.commit()
        # invalidate remote cache
        invalidate_remote_config(device_key=output_config.device_key)
    outputs = OutputConfig.query.order_by(OutputConfig.device_key).all()
    return render_template("output_config.html", devices=outputs, saved_device_id=saved_device_id)


async def telegram_bot_echo(update: Update, context: TelegramContextTypes.DEFAULT_TYPE) -> None:
    with otel_tracer().start_as_current_span("telegram.echo") as span:
        try:
            authorized_users = app_config.get("telegram", "authorized_users").split(",")
            if str(update.effective_user.id) not in authorized_users:
                log.warning("Unauthorized message", extra={"update": str(update)})
                return

            span.set_attribute("telegram.chat_id", str(update.effective_message.chat_id))
            span.set_attribute("telegram.user_id", str(update.effective_user.id))

            log.info(
                "Telegram bot message received",
                extra={
                    "bot_username": context.bot.username,
                    "message_text": update.effective_message.text,
                    "chat_id": update.effective_message.chat_id,
                },
            )

            group_info = await context.bot.get_chat(chat_id=app_config.getint("telegram", "chat_room_id"))
            bot_response = f"I am in the [{group_info.title}]({group_info.invite_link}) group."
            await update.message.reply_markdown(text=bot_response)
            span.set_status(StatusCode.OK)
        except NetworkError:
            span.set_status(StatusCode.ERROR)
            log.warning("bot handler", exc_info=True)
        except Exception:
            span.set_status(StatusCode.ERROR)
            log.exception("bot handler")
            capture_exception()


async def telegram_bot_cmd(update: Update, context: TelegramContextTypes.DEFAULT_TYPE) -> None:
    with otel_tracer().start_as_current_span("telegram.command") as span:
        try:
            authorized_users = app_config.get("telegram", "authorized_users").split(",")
            if str(update.effective_user.id) not in authorized_users:
                log.warning("Unauthorized message", extra={"update": str(update)})
                return

            span.set_attribute("telegram.command", update.effective_message.text)
            span.set_attribute("telegram.args", context.args)
            span.set_attribute("telegram.chat_id", str(update.effective_message.chat_id))
            span.set_attribute("telegram.user_id", str(update.effective_user.id))

            log.info(
                "Telegram bot command received",
                extra={
                    "bot_username": context.bot.username,
                    "command_text": update.effective_message.text,
                    "command_args": context.args,
                    "chat_id": update.effective_message.chat_id,
                },
            )
            # status update
            if update.effective_message.text.startswith("/"):
                with exception_handler(connect_url=URL_WORKER_APP, and_raise=False) as zmq_socket:
                    zmq_socket.send_pyobj({"bot": {"command": update.effective_message.text}})
            span.set_status(StatusCode.OK)
        except NetworkError:
            span.set_status(StatusCode.ERROR)
            log.warning("bot handler", exc_info=True)
        except Exception:
            span.set_status(StatusCode.ERROR)
            log.exception("bot handler")
            capture_exception()


def _trace_headers() -> dict[str, str]:
    """W3C headers for an outbound request, built while the command's span is current.

    ``run_in_executor`` does not copy the active context into the worker thread, so a
    request made from there would look untraced and start a new trace in the event
    processor. Build the carrier on the event loop and pass it in.
    """
    headers: dict[str, str] = {}
    inject_into(headers)
    return headers


def fetch_ring_devices(headers: dict[str, str] | None = None) -> list[dict]:
    """Read the latest per-device state from the event processor.

    When USE_GO_APP=true the Go processor is queried over gRPC; otherwise the
    legacy Java HTTP endpoint is used.
    """
    if use_go_backend():
        from app.grpc_client import fetch_ring_devices_grpc
        return fetch_ring_devices_grpc(headers=headers)
    api_server = app_config.get("app", "event_processor_address")
    api_method = "devices"
    response = requests.get(url=f"{api_server}/{api_method}", headers=headers, timeout=10)
    response.raise_for_status()
    devices = response.json()
    if not isinstance(devices, list):
        raise ValueError(f"Unexpected {api_method} payload")
    log.info(
        "Fetched Ring device state",
        extra={
            "api_server": api_server,
            "api_method": api_method,
            "device_count": len(devices),
            "status_code": response.status_code,
        },
    )
    return devices


def snapshot_camera_outputs() -> list[dict]:
    """The cameras the snapshot processor owns, i.e. the outputs it captures from.

    They are output configurations, not MQTT devices, so they never appear in
    ``GET /devices``; the panel database is where this application keeps them. Read in
    a worker thread with its own application context, because the bot's event loop must
    not touch the panel's session.
    """
    with flask_app.app_context():
        cameras = [
            {"device_key": row.device_key, "device_label": row.device_label}
            for row in OutputConfig.query.all()
            if (row.device_type or "").lower() == "camera"
        ]
    log.debug("Resolved snapshot cameras", extra={"camera_count": len(cameras)})
    return cameras


def request_camera_snapshots(
    device_key: str | None = None,
    camera_keys: list[str] | None = None,
    headers: dict[str, str] | None = None,
) -> dict:
    """Ask the event processor for on-demand camera snapshots.

    ``device_key`` addresses a Ring camera; ``camera_keys`` address the cameras the
    snapshot processor captures from, which are triggered over the control exchange.
    With neither, the processor addresses every Ring camera, which is what a bare
    ``/snapshot`` means. The reply says what was asked for and what was skipped, so the
    bot can report honestly instead of claiming success.

    ``headers`` carries this command's W3C trace context; the caller builds it on the
    event loop, because ``run_in_executor`` does not propagate the active context
    into the worker thread.
    """
    if use_go_backend():
        from app.grpc_client import request_snapshot_grpc
        return request_snapshot_grpc(
            device_key=device_key, camera_keys=camera_keys, headers=headers
        )
    api_server = app_config.get("app", "event_processor_address")
    api_method = "snapshot"
    params: list[tuple[str, str]] = []
    if device_key:
        params.append(("device_key", device_key))
    for camera_key in camera_keys or []:
        params.append(("camera_key", camera_key))
    response = requests.post(
        url=f"{api_server}/{api_method}",
        params=params or None,
        headers=headers,
        timeout=30,
    )
    response.raise_for_status()
    result = response.json()
    if not isinstance(result, dict):
        raise ValueError(f"Unexpected {api_method} payload")
    log.info(
        "Snapshot request accepted",
        extra={
            "api_server": api_server,
            "api_method": api_method,
            "device_key": device_key,
            "requested_count": len(result.get("requested") or []),
            "skipped_count": len(result.get("skipped") or []),
            "status_code": response.status_code,
        },
    )
    return result


async def telegram_bot_ring(update: Update, context: TelegramContextTypes.DEFAULT_TYPE) -> None:
    with otel_tracer().start_as_current_span("telegram.ring") as span:
        message = update.effective_message
        try:
            authorized_users = app_config.get("telegram", "authorized_users").split(",")
            if str(update.effective_user.id) not in authorized_users:
                log.warning("Unauthorized message", extra={"update": str(update)})
                return
            if message is None:
                return

            span.set_attribute("telegram.command", "/ring")
            span.set_attribute("telegram.chat_id", str(message.chat_id))
            span.set_attribute("telegram.user_id", str(update.effective_user.id))
            log.info(
                "Telegram bot command received",
                extra={
                    "bot_username": context.bot.username,
                    "command_text": message.text,
                    "chat_id": message.chat_id,
                },
            )

            await context.bot.send_chat_action(chat_id=message.chat_id, action=ChatAction.TYPING)
            # the state lives in the Java processor; never block the bot's loop on it
            devices = await asyncio.get_running_loop().run_in_executor(
                None, fetch_ring_devices, _trace_headers()
            )
            span.set_attribute("ring.device_count", len(devices))
            for chunk in split_message(format_ring_devices(devices)):
                await message.reply_text(
                    text=chunk,
                    disable_web_page_preview=True,
                    parse_mode=ParseMode.MARKDOWN,
                )
            span.set_status(StatusCode.OK)
        except NetworkError:
            span.set_status(StatusCode.ERROR)
            log.warning("bot handler", exc_info=True)
            if message is not None:
                await message.reply_text(text=f"{emoji.emojize(':warning:')} Telegram network problem.")
        except Exception as e:
            span.record_exception(e)
            span.set_status(StatusCode.ERROR)
            log.exception("Cannot report Ring device state")
            capture_exception()
            if message is not None:
                await message.reply_text(
                    text=f"{emoji.emojize(':warning:')} Could not read Ring device state."
                )


async def telegram_bot_snapshot(update: Update, context: TelegramContextTypes.DEFAULT_TYPE) -> None:
    with otel_tracer().start_as_current_span("telegram.snapshot") as span:
        message = update.effective_message
        try:
            authorized_users = app_config.get("telegram", "authorized_users").split(",")
            if str(update.effective_user.id) not in authorized_users:
                log.warning("Unauthorized message", extra={"update": str(update)})
                return
            if message is None:
                return

            # no argument means "every camera"; the processor decides the set
            argument = " ".join(context.args).strip() if context.args else ""
            span.set_attribute("telegram.command", "/snapshot")
            span.set_attribute("telegram.chat_id", str(message.chat_id))
            span.set_attribute("telegram.user_id", str(update.effective_user.id))
            span.set_attribute("snapshot.argument", argument)
            log.info(
                "Telegram bot command received",
                extra={
                    "bot_username": context.bot.username,
                    "command_text": message.text,
                    "command_args": context.args,
                    "chat_id": message.chat_id,
                },
            )

            await context.bot.send_chat_action(chat_id=message.chat_id, action=ChatAction.TYPING)
            # the device inventory lives in the Java processor; never block the loop on it
            devices = await asyncio.get_running_loop().run_in_executor(
                None, fetch_ring_devices, _trace_headers()
            )
            matches, selection_error = select_cameras(devices, argument or None)
            if selection_error is not None and argument:
                span.set_attribute("snapshot.outcome", "rejected")
                await message.reply_text(
                    text=selection_error,
                    disable_web_page_preview=True,
                    parse_mode=ParseMode.MARKDOWN,
                )
                return
            if selection_error is not None:
                # a bare command may have no Ring camera to address and still have
                # snapshot-processor cameras to ask, so this is not fatal
                log.info(
                    "No Ring camera available for snapshot",
                    extra={"device_count": len(devices)},
                )

            device_key = matches[0]["deviceKey"] if argument else None
            # a bare command also asks the cameras the snapshot processor captures from;
            # they are output configurations, so they have to be named explicitly
            camera_keys: list[str] = []
            if not argument:
                cameras = await asyncio.get_running_loop().run_in_executor(None, snapshot_camera_outputs)
                camera_keys = [camera["device_key"] for camera in cameras]
            span.set_attribute("snapshot.device_key", str(device_key))
            span.set_attribute("snapshot.camera_keys", len(camera_keys))
            result = await asyncio.get_running_loop().run_in_executor(
                None, request_camera_snapshots, device_key, camera_keys, _trace_headers()
            )
            requested = result.get("requested") or []
            skipped = result.get("skipped") or []
            span.set_attribute("snapshot.requested_count", len(requested))
            span.set_attribute("snapshot.skipped_count", len(skipped))
            # the device key survives the snapshot round trip; a snapshot-processor
            # picture returns under the camera's friendly label, not its key
            for camera in requested:
                snapshot_windows().open(camera.get("device_key") or camera.get("label"))
            log.info(
                "Snapshot request result",
                extra={
                    "device_key": device_key,
                    "camera_count": len(camera_keys),
                    "requested": [camera.get("label") for camera in requested],
                    "skipped": [camera.get("label") for camera in skipped],
                    "window_seconds": snapshot_windows().window_seconds,
                },
            )
            await message.reply_text(
                text=format_snapshot_result(requested, skipped),
                disable_web_page_preview=True,
                parse_mode=ParseMode.MARKDOWN,
            )
            span.set_status(StatusCode.OK)
        except NetworkError:
            span.set_status(StatusCode.ERROR)
            log.warning("bot handler", exc_info=True)
            if message is not None:
                await message.reply_text(text=f"{emoji.emojize(':warning:')} Telegram network problem.")
        except Exception as e:
            span.record_exception(e)
            span.set_status(StatusCode.ERROR)
            log.exception("Cannot request a camera snapshot")
            capture_exception()
            if message is not None:
                await message.reply_text(
                    text=f"{emoji.emojize(':warning:')} Could not request a camera snapshot."
                )


async def telegram_error_handler(update: Update, context: TelegramContextTypes.DEFAULT_TYPE) -> None:
    # do not capture because there's nothing to handle
    log.warning(msg="Telegram Bot Exception while handling an update:", exc_info=context.error)


def invalidate_remote_config(device_key):
    if use_go_backend():
        from app.grpc_client import invalidate_config_grpc
        try:
            invalidate_config_grpc(device_key, headers=_trace_headers())
        except Exception as e:
            log.warning(
                "Unable to invalidate remote configuration",
                extra={"device_key": device_key, "error": str(e)},
            )
        return
    api_server = app_config.get("app", "event_processor_address")
    api_method = "invalidate_config"
    try:
        response = requests.post(url=f"{api_server}/{api_method}", params={"device_key": device_key})
        log.debug(
            "Remote config invalidation response",
            extra={
                "status_code": response.status_code,
                "api_method": api_method,
                "api_server": api_server,
                "device_key": device_key,
                "response": str(response),
            },
        )
    except requests.exceptions.ConnectionError as e:
        log.warning(
            "Unable to invalidate remote configuration",
            extra={"api_method": api_method, "api_server": api_server, "device_key": device_key},
            exc_info=e,
        )


class BotMessage(BaseModel):
    device_label: str
    #: the device key the event carried. Stable across a snapshot round trip — the
    #: snapshot processor republishes a camera's picture under a friendly label, so a
    #: delivery window keyed on the label would miss it.
    device_key: str | None = None
    message: str
    url: str | None = None
    image: bytes | None = None
    image_timestamp: str | None = None
    timestamp: int | None = None
    #: why the input sent this message, e.g. "snapshot" when the payload was a picture
    source: str | None = None
    #: True when this message answered a ``/snapshot`` request for its camera, so
    #: the image is forwarded as taken instead of being judged by the
    #: object-detection filter. Decided when the message is queued, because the
    #: filter runs at send time and ``min_send_interval`` can defer the send
    #: beyond the request's window.
    snapshot_requested: bool | None = None
    #: W3C carrier of the event that produced this message. A send can be
    #: deferred by ``min_send_interval`` until long after that event was
    #: consumed, so the context has to travel with the queued message rather
    #: than be read from whatever happens to be the newest event at send time.
    trace_context: dict[str, str] | None = None

    def __str__(self):
        return self.message


class EventProcessor(AppThread):
    def __init__(self):
        AppThread.__init__(self, name=self.__class__.__name__)

        self.inputs = {}
        self.outputs = {}

        self._input_trigger_history = {}
        self._input_active_history = {}

        self._input_origin = {}
        self._output_origin = {}

        self._inputs_by_origin = {}
        self._outputs_by_origin = {}

        self._max_message_validity_seconds = None

        self._device_event_lru = lrucache(100)

        # TODO
        # self.event_log = zmq_socket(zmq.PUSH)

        self.bot = zmq_socket(zmq.PUSH)

        self._metric_last_posted_meter_value = 0
        self._metric_meter_value_accumulator = 0
        self._metric_last_posted_register_value = 0

    def _update_device(self, input_outputs, device_origin, origin_devices, event_origin, device):
        # device_key must always be present
        device_key = device["device_key"]
        # set the device label if that hasn't already been done
        if "device_label" not in device:
            device["device_label"] = device_key
        # associate the device with this event origin
        if event_origin not in origin_devices:
            origin_devices[event_origin] = set()
        if device_key not in origin_devices[event_origin]:
            origin_devices[event_origin].add(device_key)
        # has this device been seen?
        if device_key not in device_origin:
            device_origin[device_key] = event_origin
        elif device_origin[device_key] != event_origin:
            log.warning(
                "Device already known from another origin",
                extra={
                    "device_key": device_key,
                    "known_origin": device_origin[device_key],
                    "event_origin": event_origin,
                },
            )
        if device_key not in input_outputs:
            input_outputs[device_key] = device
        return device_key

    # noinspection PyBroadException
    def run(self):
        global _event_processor_last_event
        # bot
        if is_flag_enabled("telegram-bot"):
            self.bot.connect(URL_WORKER_TELEGRAM_BOT)
        # https://flask-sqlalchemy.palletsprojects.com/en/3.0.x/quickstart/#create-the-tables
        flask_app.app_context().push()
        # load DB config
        device_configs = []
        device_configs.extend(InputConfig.query.all())
        device_configs.extend(OutputConfig.query.all())
        # A device with auto-scheduling enabled but no transition times cannot
        # do anything useful; disable it instead of leaving a misleading
        # "enabled without scheduled times" warning in the logs.
        for device_config in device_configs:
            if device_config.auto_schedule:
                try:
                    auto_schedule_enable = normalize_schedule_time(device_config.auto_schedule_enable)
                    auto_schedule_disable = normalize_schedule_time(device_config.auto_schedule_disable)
                except ValueError:
                    auto_schedule_enable = None
                    auto_schedule_disable = None
                if auto_schedule_enable is None and auto_schedule_disable is None:
                    log.info(
                        "Disabling auto-schedule without scheduled times",
                        extra={"device_label": str(device_config)},
                    )
                    device_config.auto_schedule = False
                    device_config.auto_schedule_enable = None
                    device_config.auto_schedule_disable = None
                    db.session.add(device_config)
        db.session.commit()
        # load auto-scheduler
        with exception_handler(connect_url=URL_WORKER_AUTO_SCHEDULER, and_raise=False) as zmq_socket:
            for device_config in device_configs:
                if device_config.auto_schedule:
                    zmq_socket.send_pyobj(
                        (
                            device_config.device_key,
                            str(device_config),
                            device_config.auto_schedule,
                            device_config.auto_schedule_enable,
                            device_config.auto_schedule_disable,
                        )
                    )
        # informational notifications
        # TODO: move to UI configuration
        self.notify_not_before_time = make_timestamp(timestamp=app_config.get("info_notify", "not_before_time"))
        self.notify_not_after_time = make_timestamp(timestamp=app_config.get("info_notify", "not_after_time"))
        # message validity
        self._max_message_validity_seconds = int(app_config.get("app", "max_message_validity_seconds"))
        # set up the special input for the panic button
        self._update_device(
            input_outputs=self.inputs,
            device_origin=self._input_origin,
            origin_devices=self._inputs_by_origin,
            event_origin=DEVICE_NAME,
            device={
                "device_key": "App Panic Button",
                "device_label": "Panic Button",
                "type": "Panic Button",
            },
        )
        # set up the special input for the dash button
        self._update_device(
            input_outputs=self.inputs,
            device_origin=self._input_origin,
            origin_devices=self._inputs_by_origin,
            event_origin=DEVICE_NAME,
            device={
                "device_key": "App Dash Button",
                "device_label": "Dash Button",
                "type": "Dash Button",
            },
        )
        # set up special output for SMS (text notifications)
        self._update_device(
            input_outputs=self.outputs,
            device_origin=self._output_origin,
            origin_devices=self._outputs_by_origin,
            event_origin=DEVICE_NAME,
            device={"device_key": "SMS", "device_label": "SMS", "type": "SMS"},
        )
        with exception_handler(
            connect_url=URL_WORKER_APP,
            socket_type=zmq.PULL,
            and_raise=False,
            shutdown_on_error=True,
        ) as app_socket:
            while not threads.shutting_down:
                # write database heartbeat
                heartbeat = Heartbeat.query.first()
                now = make_timestamp()
                heartbeat.dt = now
                heartbeat.ts = now.timestamp()
                db.session.add(heartbeat)
                db.session.commit()
                # process the next event
                received = app_socket.recv_pyobj()
                # publish consumer progress so producers can report queue lag
                _event_processor_last_event = time.monotonic()
                # the carrier is a sibling of the payload: the listener removes it
                # from the body so nothing inside the body can re-parent this hop
                event, carrier = split_zmq_message(received)
                parent_ctx = extract_context(carrier)
                has_trace_parent = bool(carrier) and has_remote_parent(parent_ctx)
                span_ctx = (
                    otel_tracer().start_as_current_span(
                        "event.receive",
                        context=parent_ctx,
                        kind=SpanKind.CONSUMER,
                    ) if has_trace_parent else nullcontext(None)
                )
                with span_ctx as receive_span:
                    if not isinstance(event, dict):
                        log.debug("Malformed event; expecting dictionary.")
                        continue
                    if has_trace_parent:
                        receive_span.set_attribute("event.has_trace_parent", True)
                    if "sms" in event:
                        sms_message = event["sms"]
                        if is_flag_enabled("telegram-bot"):
                            log.debug("Sending payload to bot", extra={"event_keys": list(event.keys())})
                            # the bot reads the carrier from the payload it is
                            # given, so refresh that payload (not the envelope)
                            # with this hop's span: telegram.send then continues
                            # this trace instead of the Java producer's
                            if isinstance(sms_message, dict):
                                inject_into(sms_message)
                            self.bot.send_pyobj(sms_message)
                            log.debug("Sent payload to bot...")
                        else:
                            log.warning(
                                "Not sending message to Telegram bot, disabled with feature flag",
                                extra={"sms_part_count": len(sms_message)},
                            )
                        continue
                    if "output_triggered" in event:
                        if is_flag_enabled("telegram-bot"):
                            inject_into(event)
                            self.bot.send_pyobj(event)
                        continue
                    for event_origin, event_data in list(event.items()):
                        if not isinstance(event_data, dict):
                            log.warning(
                                "Ignoring non-dict event format",
                                extra={
                                    "event_origin": event_origin,
                                    "event_class": str(event_data.__class__),
                                    "event_data": str(event_data),
                                },
                            )
                            continue
                        if "timestamp" in event_data:
                            str_timestamp = event_data["timestamp"]
                            log.debug(
                                "Event timestamp",
                                extra={"event_origin": event_origin, "event_timestamp": str_timestamp},
                            )
                            timestamp = make_timestamp(str_timestamp)
                        else:
                            timestamp = make_timestamp()
                            log_msg = "Message has no 'timestamp' so it can't be filtered if stale; using current time"
                            log_fields = {"event_origin": event_origin, "timestamp_used": make_iso_timestamp(timestamp)}
                            if "active_devices" in event_data or "outputs_triggered" in event_data:
                                log.warning(log_msg, extra=log_fields)
                            else:
                                log.debug(log_msg, extra=log_fields)
                        if event_origin == "device_info_input":
                            self._update_device(
                                input_outputs=self.inputs,
                                device_origin=self._input_origin,
                                origin_devices=self._inputs_by_origin,
                                event_origin=DEVICE_NAME,
                                device=event_data,
                            )
                            di: DeviceInfo = DeviceInfo.model_validate(event_data)
                            ic = InputConfig.query.filter_by(device_key=di.device_key).first()
                            if ic is None:
                                log.info(
                                    "Adding new input configuration",
                                    extra={"device_key": di.device_key, "device_label": di.device_label},
                                )
                                db.session.add(
                                    InputConfig(
                                        device_key=di.device_key,
                                        device_label=di.device_label,
                                        device_type=di.device_type,
                                        group_name=di.group_name,
                                        customized=None,
                                        auto_schedule=None,
                                        auto_schedule_enable=None,
                                        auto_schedule_disable=None,
                                        device_enabled=None,
                                        trigger_latch_duration=None,
                                        multi_trigger_rate=None,
                                        multi_trigger_interval=None,
                                        activation_escalation=None,
                                        info_notify=None,
                                    )
                                )
                                db.session.commit()
                        elif event_origin == "device_info_output":
                            self._update_device(
                                input_outputs=self.outputs,
                                device_origin=self._output_origin,
                                origin_devices=self._outputs_by_origin,
                                event_origin=DEVICE_NAME,
                                device=event_data,
                            )
                            di: DeviceInfo = DeviceInfo.model_validate(event_data)
                            oc = OutputConfig.query.filter_by(device_key=di.device_key).first()
                            if oc is None:
                                log.info(
                                    "Adding new output configuration",
                                    extra={"device_key": di.device_key, "device_label": di.device_label},
                                )
                                db.session.add(
                                    OutputConfig(
                                        device_key=di.device_key,
                                        device_label=di.device_label,
                                        device_type=di.device_type,
                                        device_params=None,
                                        trigger_topic=None,
                                        trigger_interval=None,
                                        device_enabled=None,
                                        auto_schedule=None,
                                        auto_schedule_enable=None,
                                        auto_schedule_disable=None,
                                    )
                                )
                                db.session.commit()
                        elif event_origin == "auto-scheduler":
                            device_key = event_data["device_key"]
                            device_label = event_data["device_label"]
                            device_enable = event_data["device_state"]
                            log.info(
                                "Auto-scheduler updating device",
                                extra={"device_label": device_label, "enabled": device_enable},
                            )
                            device_config = InputConfig.query.filter_by(device_key=device_key).first()
                            if device_config is None:
                                device_config = OutputConfig.query.filter_by(device_key=device_key).first()
                            device_config.device_enabled = device_enable
                            db.session.add(device_config)
                            db.session.commit()
                            invalidate_remote_config(device_key=device_key)
                            # skip further processing because of enable/disable
                            continue
                        elif event_origin == "bot":
                            log.debug("Bot command received", extra={"event_data": str(event_data)})
                            bot_command = event_data["command"].split()
                            bot_command_base = bot_command[0]
                            bot_command_args = None
                            if len(bot_command) > 0:
                                bot_command_args = bot_command[1:]
                            input_enable = None
                            output_enable = None
                            if bot_command_base.startswith("/outputon"):
                                output_enable = True
                            elif bot_command_base.startswith("/outputoff"):
                                output_enable = False
                            elif bot_command_base.startswith("/inputon"):
                                input_enable = True
                            elif bot_command_base.startswith("/inputoff"):
                                input_enable = False
                            state = "enable"
                            if not input_enable or not output_enable:
                                state = "disable"
                            bot_reply = f"No devices to {state}."
                            device_configs = list()
                            if bot_command_args:
                                for bot_command_arg in bot_command_args:
                                    device_config = list()
                                    # https://stackoverflow.com/questions/3325467/sqlalchemy-equivalent-to-sql-like-statement
                                    sql_search = f"%{bot_command_arg}%"
                                    if input_enable is not None:
                                        device_config = (
                                            InputConfig.query.filter(
                                                or_(
                                                    InputConfig.device_key.like(sql_search),
                                                    InputConfig.device_label.like(sql_search),
                                                    InputConfig.group_name.like(sql_search),
                                                )
                                            )
                                            .order_by(InputConfig.device_key)
                                            .all()
                                        )
                                    elif output_enable is not None:
                                        device_config = (
                                            OutputConfig.query.filter(
                                                or_(
                                                    OutputConfig.device_key.like(sql_search),
                                                    OutputConfig.device_label.like(sql_search),
                                                )
                                            )
                                            .order_by(OutputConfig.device_key)
                                            .all()
                                        )
                                    # collect all configurations matched
                                    log.debug(
                                        "Devices matched",
                                        extra={
                                            "match_count": len(device_config),
                                            "search_term": bot_command_arg,
                                            "state": state,
                                        },
                                    )
                                    if device_config:
                                        device_configs.extend(device_config)
                            else:
                                device_config = list()
                                if input_enable is not None:
                                    # wildcard action is constrained to devices where auto-scheduling is enabled
                                    device_config = (
                                        InputConfig.query.filter(InputConfig.auto_schedule.isnot(None))
                                        .order_by(InputConfig.device_key)
                                        .all()
                                    )
                                    log.debug(
                                        "Devices with auto-schedule not null",
                                        extra={"device_count": len(device_config), "state": state},
                                    )
                                elif output_enable is not None:
                                    device_config = OutputConfig.query.order_by(OutputConfig.device_key).all()
                                if len(device_config) > 0:
                                    log.debug(
                                        "Devices selected",
                                        extra={"device_count": len(device_config), "state": state},
                                    )
                                    device_configs.extend(device_config)
                            # process all collected inputs
                            devices_updated = []
                            device_enable = input_enable
                            if device_enable is None:
                                device_enable = output_enable
                            if len(device_configs) > 0:
                                for dc in device_configs:
                                    if dc.device_enabled != device_enable:
                                        devices_updated.append(dc.device_key)
                                        log.debug(
                                            "Updating device state",
                                            extra={
                                                "device_key": dc.device_key,
                                                "group_name": getattr(dc, 'group_name', None),
                                                "state": state,
                                            },
                                        )
                                        dc.device_enabled = device_enable
                                        # update the database
                                        db.session.add(dc)
                                        # update auto-scheduled inputs
                                        if input_enable is not None and dc.auto_schedule is not None:
                                            # update the auto-scheduler task
                                            with exception_handler(
                                                connect_url=URL_WORKER_AUTO_SCHEDULER,
                                                and_raise=False,
                                            ) as zmq_socket:
                                                if device_enable:
                                                    # restore auto-schedule actions
                                                    zmq_socket.send_pyobj(
                                                        (
                                                            dc.device_key,
                                                            str(dc),
                                                            dc.auto_schedule,
                                                            dc.auto_schedule_enable,
                                                            dc.auto_schedule_disable,
                                                        )
                                                    )
                                                else:
                                                    # disable runtime auto-scheduling actions
                                                    zmq_socket.send_pyobj(
                                                        (
                                                            dc.device_key,
                                                            str(dc),
                                                            None,
                                                            None,
                                                            None,
                                                        )
                                                    )
                                if len(devices_updated) > 0:
                                    db.session.commit()
                                    for device_key in devices_updated:
                                        invalidate_remote_config(device_key=device_key)
                                bot_reply = f"{len(devices_updated)} devices changed to {state}."
                            else:
                                log.warning("No devices matched", extra={"state": state})
                            log.debug(
                                "Bot command result",
                                extra={"devices_updated": len(devices_updated), "state": state},
                            )
                            if is_flag_enabled("telegram-bot"):
                                bot_notification = BotMessage(
                                    device_label="notification", message=bot_reply
                                ).model_dump()
                                self.bot.send_pyobj(bot_notification)
                            else:
                                log.warning(
                                    "Not sending message to Telegram bot, disabled with feature flag",
                                    extra={"reply_length": len(bot_reply)},
                                )
                            # stop processing
                            if not bot_command_base.startswith("/report"):
                                # no further processing needed after enable/disable
                                continue
        try_close(self.bot)


def _device_from_dict(device_dict: dict) -> Device:
    """Construct a Device from a dict, handling field renames and unknown fields."""
    device_data = dict(device_dict)
    if "type" in device_data and "type_" not in device_data:
        device_data["type_"] = device_data.pop("type")
    if "device_type" not in device_data:
        # device_type is required; fall back to type_ if available
        device_data["device_type"] = device_data.get("type_", "unknown")
    # filter to only valid Device dataclass fields
    valid_fields = {f.name for f in fields(Device)}
    device_data = {k: v for k, v in device_data.items() if k in valid_fields}
    return Device(**device_data)


_snapshot_windows: SnapshotWindows | None = None


def snapshot_windows() -> SnapshotWindows:
    """The ``/snapshot`` delivery windows, shared by the command and the send loop.

    The command handler opens a window; ``tbot_run`` is what applies the image
    filter, so the registry has to be process wide rather than per handler.
    """
    global _snapshot_windows
    if _snapshot_windows is None:
        window_seconds = app_config.getfloat(
            "telegram", "snapshot_window_seconds", fallback=DEFAULT_WINDOW_SECONDS
        )
        _snapshot_windows = SnapshotWindows(window_seconds=window_seconds)
    return _snapshot_windows



#: Seconds a resolved `telegram-bot` feature flag is trusted. The check is a
#: blocking 1Password Connect request, so it is made off the event loop and not
#: once per receive-loop iteration.
BOT_FLAG_TTL_SECONDS = 5.0
#: How often a receive loop that saw the flag disabled re-checks it.
BOT_FLAG_DISABLED_POLL_SECONDS = 30.0
#: Restart policy for the ZMQ -> Telegram receive coroutine. It is the only
#: consumer of the in-process bot queue, so when it stops every notification
#: stops too, while the Telegram polling loop keeps running.
BOT_RESTART_MIN_SECONDS = 2.0
BOT_RESTART_MAX_SECONDS = 60.0
BOT_RESTART_RESET_SECONDS = 60.0

_bot_flag_value: bool | None = None
_bot_flag_checked_at = 0.0
_bot_flag_failure_reported = False


async def telegram_bot_flag_enabled() -> bool:
    """Return whether the bot should keep receiving, without blocking the loop.

    ``is_flag_enabled`` performs a blocking 1Password Connect request. Called
    directly from the receive loop it made every iteration a network call, and a
    transient failure ended the loop for good: the Telegram application kept
    polling, nothing logged, nothing restarted it, and every later notification
    was silently dropped. The value is therefore cached briefly (a disable still
    takes effect within seconds) and refreshed in a worker thread; a failed
    refresh keeps the last known value instead of raising.
    """
    global _bot_flag_value, _bot_flag_checked_at, _bot_flag_failure_reported
    now = time.monotonic()
    if _bot_flag_value is not None and now - _bot_flag_checked_at < BOT_FLAG_TTL_SECONDS:
        return _bot_flag_value
    try:
        value = bool(await asyncio.to_thread(is_flag_enabled, "telegram-bot"))
    except Exception:
        if not _bot_flag_failure_reported:
            capture_exception()
            log.warning(
                "Cannot evaluate the telegram-bot feature flag; keeping the last known value",
                exc_info=True,
            )
            _bot_flag_failure_reported = True
        _bot_flag_checked_at = now
        # The bot thread is only started when the flag was enabled, so an
        # unknown value must not stop delivery.
        if _bot_flag_value is None:
            _bot_flag_value = True
        return _bot_flag_value
    _bot_flag_failure_reported = False
    _bot_flag_value = value
    _bot_flag_checked_at = now
    return value


class TBot(AppThread, Closable):
    def __init__(self, chat_id, sns_fallback=False):
        AppThread.__init__(self, name=self.__class__.__name__)
        Closable.__init__(self, connect_url=URL_WORKER_TELEGRAM_BOT, is_async=True)
        self.chat_id = chat_id
        self.sns_fallback = sns_fallback
        self._shutdown = False

    @staticmethod
    def build_device_message(timestamp, input_device: Device) -> BotMessage:
        device_label = input_device.device_label
        if device_label is None:
            device_label = input_device.device_key
        event_detail = ""
        if input_device.event_detail:
            event_detail = f" {input_device.event_detail}"
        # include a timestamp in this SMS message
        message = f"{device_label}{event_detail} ({timestamp.hour}:{str(timestamp.minute).zfill(2)})"
        image_data = None
        if input_device.image:
            image_data = input_device.image
        image_timestamp = None
        if input_device.image_timestamp:
            image_timestamp = input_device.image_timestamp
        return BotMessage(
            device_label=device_label,
            device_key=input_device.device_key,
            message=message,
            url=input_device.storage_url,
            image=image_data,
            image_timestamp=image_timestamp,
            source=input_device.event_detail,
        )

    @staticmethod
    def include_image(message: BotMessage) -> bool:
        return include_image_message(
            source=message.source,
            text=str(message),
            only_with_people=app_config.getboolean("telegram", "image_send_only_with_people"),
            snapshot_requested=message.snapshot_requested,
        )

    @staticmethod
    async def tbot_run(t_app: TelegramApp, zmq_socket, chat_id):
        poller = Poller()
        poller.register(zmq_socket, zmq.POLLIN)
        pending_by_label = OrderedDict()
        log.debug("Waiting for events to forward to Telegram bot", extra={"chat_id": chat_id})
        call_again_timestamp = 0
        min_send_interval = app_config.getint("telegram", "min_send_interval")
        last_sent = 0
        while not threads.shutting_down:
            if not await telegram_bot_flag_enabled():
                log.info(
                    "Telegram bot disabled by feature flag; pausing the receive loop",
                    extra={"chat_id": chat_id},
                )
                return
            now = round(time.time())
            event = None
            try:
                events = await poller.poll(timeout=1000)
            except ZMQError:
                # A failed poll is transient; letting it escape ended the loop
                # for good and stopped every later notification.
                capture_exception()
                log.exception("Cannot poll the ZMQ channel for Telegram messages.")
                await asyncio.sleep(1)
                continue
            if zmq_socket in dict(events):
                try:
                    event = await zmq_socket.recv_pyobj()
                except ZMQError:
                    log.exception("Cannot get message from ZMQ channel.")
            if event is None and not pending_by_label:
                continue
            try:
                    if isinstance(event, dict):
                        input_device: Device = None
                        output_device: Device = None
                        message = None
                        try:
                            if "active_input" in event:
                                input_device = _device_from_dict(event["active_input"])
                                log.debug("Input device for message", extra={"input_device": str(input_device)})
                            elif "output_triggered" in event:
                                output_device = _device_from_dict(event["output_triggered"])
                                log.debug("Output device for message", extra={"output_device": str(output_device)})
                            else:
                                message = BotMessage(**event)
                        except Exception:
                            log.warning("Bot message unpack problem", exc_info=True)
                            continue
                        timestamp = None
                        if "timestamp" in event:
                            timestamp = make_timestamp(timestamp=event["timestamp"], as_tz=user_tz)
                        else:
                            log.warning('No timestamp included in event message; using "now"')
                            timestamp = make_timestamp(as_tz=user_tz)
                        log.debug(
                            "Message context",
                            extra={
                                "input_device": str(input_device),
                                "output_device": str(output_device),
                                "message_timestamp": str(timestamp),
                            },
                        )
                        if message is None and input_device is not None:
                            message = TBot.build_device_message(timestamp=timestamp, input_device=input_device)
                        message.timestamp = make_unix_timestamp(timestamp=timestamp, as_tz=timezone("UTC"))
                        # the send can be deferred by min_send_interval until
                        # long after this event was consumed; keep its carrier
                        # on the message so the trace is not restarted then
                        message.trace_context = carrier_from_message(event)
                        # the filter runs at send time, which min_send_interval can
                        # defer past the request's window, so decide while queueing.
                        # The device key is checked first: a snapshot processor picture
                        # returns under the camera's label, which a request never used.
                        message.snapshot_requested = snapshot_windows().is_open(
                            message.device_key
                        ) or snapshot_windows().is_open(message.device_label)
                        try:
                            queued = pending_by_label[message.device_label]
                        except KeyError:
                            queued = deque()
                            pending_by_label[message.device_label] = queued
                        log.debug(
                            "Queueing message",
                            extra={
                                "device_label": message.device_label,
                                "message_timestamp": message.timestamp,
                                "queued_count": len(queued),
                            },
                        )
                        queued.append(message)
                    if now < call_again_timestamp:
                            log.debug(
                            "Enforced rate limiting of message queue",
                            extra={
                                "device_count": len(pending_by_label),
                                "backoff_seconds": call_again_timestamp - now,
                            },
                        )
                            continue
                    time_since_sent = now - last_sent
                    if time_since_sent < min_send_interval:
                        log.debug(
                            "Elective rate limiting of message queue",
                            extra={
                                "device_count": len(pending_by_label),
                                "time_since_sent_seconds": time_since_sent,
                                "min_send_interval_seconds": min_send_interval,
                            },
                        )
                        continue
                    pending = None
                    device_label = None
                    while not pending:
                        try:
                            device_label, pending = pending_by_label.popitem(last=False)
                        except KeyError:
                            break
                    if not pending:
                        log.error("No queued messages for any device.")
                        continue
                    message = pending.popleft()
                    # the oldest queued message names the trace this batch
                    # belongs to; a rate-limited flush must continue it rather
                    # than parent on whatever event happens to be newest now
                    batch_trace_context = carrier_from_message(message.trace_context)
                    image_batch = []
                    while True:
                        log.debug(
                            "Processing message",
                            extra={
                                "device_label": message.device_label,
                                "message_timestamp": message.timestamp,
                                "queued_count": len(pending),
                            },
                        )
                        if message.image:
                            if TBot.include_image(message=message):
                                if len(image_batch) < MediaGroupLimit.MAX_MEDIA_LENGTH:
                                    caption_entities = None
                                    if message.url:
                                        caption_entities = [
                                            MessageEntity(
                                                type=MessageEntity.TEXT_LINK,
                                                offset=0,
                                                length=len(device_label),
                                                url=message.url,
                                            )
                                        ]
                                    log.debug(
                                        "Batching image",
                                        extra={
                                            "device_label": device_label,
                                            "message_timestamp": message.timestamp,
                                            "image_timestamp": message.image_timestamp,
                                            "chat_id": chat_id,
                                            "caption": str(message),
                                            "batch_size": len(image_batch),
                                        },
                                    )
                                    image_batch.append(
                                        InputMediaPhoto(
                                            media=BytesIO(message.image),
                                            caption=str(message),
                                            caption_entities=caption_entities,
                                        )
                                    )
                                else:
                                    log.debug(
                                        "Re-enqueueing events, image batch full",
                                        extra={
                                            "remaining_count": len(pending),
                                            "device_label": device_label,
                                            "batch_size": len(image_batch),
                                        },
                                    )
                                    pending_by_label[device_label] = pending
                                    break
                            else:
                                log.debug(
                                    "Filtering out image message",
                                    extra={
                                        "device_label": message.device_label,
                                        "message_timestamp": message.timestamp,
                                        "queued_count": len(pending),
                                    },
                                )
                        try:
                            message = pending.popleft()
                            log.debug(
                                "Fetched newer pending message",
                                extra={
                                    "device_label": message.device_label,
                                    "message_timestamp": message.timestamp,
                                },
                            )
                        except IndexError:
                            break
                    parent_ctx = extract_context(batch_trace_context)
                    with otel_tracer().start_as_current_span(
                        "telegram.send", context=parent_ctx, kind=SpanKind.CLIENT
                    ) as send_span:
                        send_span.set_attribute("messaging.system", "telegram")
                        send_span.set_attribute("messaging.destination", str(chat_id))
                        send_span.set_attribute("image_count", len(image_batch))
                        send_span.set_attribute("device_label", str(device_label))
                        try:
                            if len(image_batch) > 0:
                                log.info(
                                    "Sending image group",
                                    extra={
                                        "chat_id": chat_id,
                                        "image_count": len(image_batch),
                                    },
                                )
                                await t_app.bot.send_media_group(
                                    chat_id=chat_id,
                                    media=image_batch,
                                    read_timeout=300,
                                    write_timeout=300,
                                    connect_timeout=300,
                                    pool_timeout=300,
                                )
                            if not message.image:
                                log.info(
                                    "Sending non-image message",
                                    extra={
                                        "device_label": device_label,
                                        "message_timestamp": message.timestamp,
                                        "chat_id": chat_id,
                                        "caption": str(message),
                                    },
                                )
                                await t_app.bot.send_message(chat_id=chat_id, text=str(message), parse_mode="Markdown")
                            send_span.set_status(StatusCode.OK)
                        except RetryAfter as e:
                            send_span.record_exception(e)
                            send_span.set_status(StatusCode.ERROR)
                            call_again_timestamp = now + e.retry_after
                            log.debug(
                                "Telegram rate limit, deferring calls",
                                extra={
                                    "retry_after_seconds": e.retry_after,
                                    "call_again_timestamp": call_again_timestamp,
                                },
                            )
                            continue
                        except (TimedOut, ConnectError) as e:
                            send_span.record_exception(e)
                            send_span.set_status(StatusCode.ERROR)
                            log.warning("Telegram send problem", exc_info=e)
                            continue
                    last_sent = now
            except Exception:
                capture_exception()
                log.exception("General issue with bot message processing.")

    @staticmethod
    async def tbot_supervise(t_app: TelegramApp, zmq_socket, chat_id):
        """Keep ``tbot_run`` alive for the life of the Telegram application.

        ``tbot_run`` owns the ZMQ -> Telegram hand-off, so when it returns or
        raises every notification stops while ``run_polling`` carries on. Until
        this wrapper existed the failure was invisible: the coroutine's future
        was only inspected after polling returned, which it never does. A
        failure is now logged, sent to Sentry, and retried with a bounded
        backoff; a long healthy stretch resets the backoff so a crash loop
        cannot hammer the chat.
        """
        backoff = BOT_RESTART_MIN_SECONDS
        while not threads.shutting_down:
            started = time.monotonic()
            try:
                await TBot.tbot_run(t_app=t_app, zmq_socket=zmq_socket, chat_id=chat_id)
            except asyncio.CancelledError:
                raise
            except Exception:
                capture_exception()
                log.exception(
                    "Telegram bot receive loop failed; restarting",
                    extra={"backoff_seconds": backoff},
                )
            else:
                if threads.shutting_down:
                    return
                if not await telegram_bot_flag_enabled():
                    log.info(
                        "Telegram bot is disabled by feature flag; waiting for it to be enabled",
                        extra={"chat_id": chat_id, "poll_seconds": BOT_FLAG_DISABLED_POLL_SECONDS},
                    )
                    while not threads.shutting_down and not await telegram_bot_flag_enabled():
                        await asyncio.sleep(BOT_FLAG_DISABLED_POLL_SECONDS)
                    backoff = BOT_RESTART_MIN_SECONDS
                    continue
                # A return with the flag still enabled is unexpected; treat it
                # as a failure rather than letting delivery stop.
                log.warning(
                    "Telegram bot receive loop returned unexpectedly; restarting",
                    extra={"backoff_seconds": backoff},
                )
            if time.monotonic() - started > BOT_RESTART_RESET_SECONDS:
                backoff = BOT_RESTART_MIN_SECONDS
            await asyncio.sleep(backoff)
            backoff = min(backoff * 2, BOT_RESTART_MAX_SECONDS)

    @staticmethod
    def _log_outcome(outcome: Future) -> None:
        """Report a receive supervisor that ended while Telegram keeps polling."""
        if outcome.cancelled():
            return
        exc = outcome.exception()
        if exc is not None:
            capture_exception(error=exc)
            log.error("Telegram bot receive loop stopped with an exception.", exc_info=exc)

    def run(self):
        log.debug("Creating asyncio event loop...")
        loop = asyncio.new_event_loop()
        asyncio.set_event_loop(loop)
        log.debug("Creating Telegram application...")
        telegram_application = TelegramApp.builder().token(creds.get_creds(f"Telegram/{APP_NAME}/token")).build()
        telegram_application.add_handler(TelegramCommandHandler(command="ring", callback=telegram_bot_ring))
        telegram_application.add_handler(TelegramCommandHandler(command="snapshot", callback=telegram_bot_snapshot))
        telegram_application.add_handler(TelegramCommandHandler(command="inputon", callback=telegram_bot_cmd))
        telegram_application.add_handler(TelegramCommandHandler(command="inputoff", callback=telegram_bot_cmd))
        telegram_application.add_handler(TelegramCommandHandler(command="outputon", callback=telegram_bot_cmd))
        telegram_application.add_handler(TelegramCommandHandler(command="outputoff", callback=telegram_bot_cmd))
        telegram_application.add_handler(TelegramMessageHandler(filters.TEXT & ~filters.COMMAND, telegram_bot_echo))
        telegram_application.add_error_handler(callback=telegram_error_handler)
        self.t_app = telegram_application
        log.debug("Registering coroutine for ZMQ-Telegram messages...")
        self.get_socket()
        outcome = asyncio.run_coroutine_threadsafe(
            TBot.tbot_supervise(t_app=self.t_app, zmq_socket=self.socket, chat_id=self.chat_id),
            loop,
        )
        # The receive loop is the only consumer of the bot queue, so its failure
        # must be reported even though run_polling never returns to read it.
        outcome.add_done_callback(TBot._log_outcome)
        log.debug("Starting Telegram application...")
        self.t_app.run_polling(stop_signals=None)
        log.debug("Waiting for coroutine exceptions...")
        exc = outcome.exception()
        if exc is not None:
            log.warning("Completed with exception.", exc_info=exc)
        log.debug("Closing event loop...")
        loop.close()
        self.shutdown()
        log.info("Shutdown complete.")

    def shutdown(self):
        # TODO: shut down Telegram bot from external
        # event loop if stop_signals=None
        if not self._shutdown:
            log.debug("Closing ZMQ socket...")
            self.close()
            self._shutdown = True


class AutoScheduler(AppThread):
    def __init__(self):
        AppThread.__init__(self, name=self.__class__.__name__)
        self._is_enabled_cached = None
        self._is_enabled_ttl = 0.0

    @property
    def is_enabled(self):
        now = time.time()
        if self._is_enabled_cached is not None and now < self._is_enabled_ttl:
            return self._is_enabled_cached
        config_autoscheduler_enabled = False
        with flask_app.app_context():
            config_autoscheduler = GeneralConfig.query.filter_by(config_key=CONFIG_AUTO_SCHEDULER).first()
            if config_autoscheduler:
                config_autoscheduler_enabled = bool(int(config_autoscheduler.config_value))
        self._is_enabled_cached = config_autoscheduler_enabled
        self._is_enabled_ttl = now + 30
        return config_autoscheduler_enabled

    @staticmethod
    def update_device(device_key, device_label, device_state):
        log.info("Scheduler triggered", extra={"device_label": device_label, "enabled": device_state})
        with exception_handler(
            connect_url=URL_WORKER_APP,
            socket_type=zmq.PUSH,
            and_raise=False,
            shutdown_on_error=False,
        ) as zmq_socket:
            zmq_socket.send_pyobj(
                {
                    "auto-scheduler": {
                        "device_key": device_key,
                        "device_label": device_label,
                        "device_state": device_state,
                    }
                }
            )

    def _schedule(self, device_key, device_label, schedule_time, device_state):
        log.info(
            "Setting auto-schedule",
            extra={
                "device_label": device_label,
                "enabled": device_state,
                "schedule_time": schedule_time,
                "tz": str(user_tz),
            },
        )
        schedule.every().day.at(schedule_time, user_tz).do(
            AutoScheduler.update_device, device_key, device_label, device_state
        ).tag(device_key)

    # noinspection PyBroadException
    def run(self):
        if not self.is_enabled:
            log.warning("Auto-scheduler is not enabled; scheduled changes will not run.")
        with exception_handler(
            connect_url=URL_WORKER_AUTO_SCHEDULER,
            socket_type=zmq.PULL,
            and_raise=False,
            shutdown_on_error=True,
        ) as zmq_socket:
            while not threads.shutting_down:
                next_message = False
                # trigger any scheduled work
                if self.is_enabled:
                    schedule.run_pending()
                # look for device updates
                device_key = None
                try:
                    (
                        device_key,
                        device_label,
                        auto_schedule,
                        auto_schedule_enable,
                        auto_schedule_disable,
                    ) = zmq_socket.recv_pyobj(flags=zmq.NOBLOCK)
                    next_message = True
                except ZMQError:
                    # ignore, no data
                    next_message = False
                if device_key:
                    # clear any previous schedule
                    log.info("Removing auto-schedule", extra={"device_label": device_label})
                    schedule.clear(device_key)
                    if auto_schedule:
                        log.info(
                            "Resetting auto-schedule",
                            extra={
                                "device_label": device_label,
                                "disable_at": auto_schedule_disable,
                                "enable_at": auto_schedule_enable,
                            },
                        )
                        scheduled = 0
                        for schedule_time, device_state in (
                            (auto_schedule_disable, False),
                            (auto_schedule_enable, True),
                        ):
                            log_fields = {
                                "device_label": device_label,
                                "enabled": device_state,
                                "schedule_time": schedule_time,
                            }
                            try:
                                schedule_time = normalize_schedule_time(schedule_time)
                            except ValueError:
                                # configuration-derived; never an application error
                                log.warning("Ignoring invalid auto-schedule time", extra=log_fields)
                                continue
                            if schedule_time is None:
                                log.debug("Auto-schedule time not set", extra=log_fields)
                                continue
                            try:
                                # install a new schedule
                                self._schedule(
                                    device_key=device_key,
                                    device_label=device_label,
                                    schedule_time=schedule_time,
                                    device_state=device_state,
                                )
                            except ScheduleValueError:
                                log.exception("Unable to schedule.", extra=log_fields)
                                continue
                            scheduled += 1
                        if not scheduled:
                            log.warning(
                                "Auto-schedule enabled without scheduled times",
                                extra={"device_label": device_label},
                            )
                    else:
                        log.warning("Disabled auto-schedule", extra={"device_label": device_label})
                # don't spin
                if not next_message:
                    threads.interruptable_sleep.wait(10)


# Seconds an idle HTTP keep-alive connection is held open by the API server.
# Clients must retire their pooled connections sooner than this (the Java event
# processor sets jdk.httpclient.keepalive.timeout in app_entrypoint.sh); a client
# that reuses a socket this server has already closed gets no response bytes at
# all. Override with API_KEEP_ALIVE_SECONDS for slow/non-standard clients.
API_KEEP_ALIVE_SECONDS = int(os.environ.get("API_KEEP_ALIVE_SECONDS", "60"))


class ApiServer(Thread):
    def __init__(self):
        super().__init__(name=self.__class__.__name__)
        self.server = None

        config = uvicorn.Config(
            # app="app.__main__:api_app",
            app=api_app,
            host="0.0.0.0",
            # host=app_config.get("api", "host"),
            port=int(app_config.get("flask", "http_port")),
            log_level="warning",
            timeout_graceful_shutdown=1,
            # Idle keep-alive lifetime for client connections. uvicorn closes an
            # idle connection without sending a response; a client that reuses
            # such a socket sees "HTTP/1.1 header parser received no bytes".
            # uvicorn does not advertise this timeout, so the Java event
            # processor retires its pooled sockets first (see
            # JAVA_CLIENT_KEEPALIVE_SECONDS in app_entrypoint.sh). Keep this
            # comfortably above that client-side value.
            timeout_keep_alive=API_KEEP_ALIVE_SECONDS,
        )
        self.server = uvicorn.Server(config)

    def run(self):
        log.debug("Starting API server...")
        self.server.run()
        log.info("API server is finished.")

    def shutdown(self):
        if self.server:
            log.debug("API server shutting down", extra={"class_name": self.__class__.__name__})
            # emulate signal handler latch in server.handle_exit()
            self.server.should_exit = True
            self.server.force_exit = True


async def main():
    global creds
    # sentry instrumentation
    log.debug("Loading Sentry.io instrumentation...")
    sentry_sdk.init(
        enable_logs=True,
        integrations=[
            AsyncioIntegration(),
            FlaskIntegration(transaction_style="url"),
            SysExitIntegration(capture_successful_exits=True),
            ThreadingIntegration(propagate_scope=True),
        ],
        send_default_pii=True,
    )
    # export process FD usage and live ZMQ socket count as OTEL gauges
    _register_fd_gauges()
    # ensure proper signal handling; must be main thread
    log.debug("Installing signal handlers...")
    signal_handler = SignalHandler()
    if not threads.shutting_down:
        log.debug("Creating application threads...")
        # bind listeners first
        mq_server_address = app_config.get("rabbitmq", "server_address").split(",")
        mq_exchange_name = app_config.get("rabbitmq", "mq_exchange")
        mq_listener_sms = TracingZMQListener(
            zmq_url=URL_WORKER_APP,
            mq_server_address=mq_server_address,
            mq_exchange_name=f"{mq_exchange_name}_control",
            mq_topic_filter="event.trigger.sms",
            mq_exchange_type="direct",
        )
        auto_scheduler = AutoScheduler()
        event_processor = EventProcessor()
        # configure Telegram bot
        telegram_bot = None
        if is_flag_enabled("telegram-bot"):
            telegram_bot = TBot(
                chat_id=app_config.getint("telegram", "chat_room_id"),
                sns_fallback=app_config.getboolean("telegram", "sns_fallback_enabled"),
            )
        else:
            log.warning("Not running Telegram bot client due to feature flag.")
        # start the nanny
        nanny = threading.Thread(daemon=True, name="nanny", target=thread_nanny, args=(signal_handler,))
        # not tracked by nanny because this is used for Flask bootstrap
        server = ApiServer()
        try:
            log.debug("Starting app threads", extra={"app_name": APP_NAME})
            # start the binders
            event_processor.start()
            if telegram_bot:
                telegram_bot.start()
            # start the connectors
            auto_scheduler.start()
            mq_listener_sms.start()
            # HTTP APIs
            server.start()
            # get supporting services going
            nanny.start()
            api_app.state.startup_complete = True
            api_app.state.health_state.mark_ready()
            log.info("Startup complete.")
            # block on threading event
            threads.interruptable_sleep.wait()
        finally:
            die()
            log.debug("Shutting down component", extra={"component": "API server"})
            server.shutdown()
            if telegram_bot:
                log.debug("Shutting down component", extra={"component": "Telegram Bot"})
                telegram_bot.shutdown()
            log.debug("Shutting down component", extra={"component": "Rabbit MQ listener bridge"})
            mq_listener_sms.stop()
            api_app.state.health_state.mark_not_ready()
            api_app.state.health_state.mark_unhealthy("shutting down")
            zmq_term()
            # Force-flush OTEL trace provider on shutdown
            try:
                provider = otel_trace.get_tracer_provider()
                if hasattr(provider, "force_flush"):
                    provider.force_flush()
            except Exception:
                pass
        bye()


if __name__ == "__main__":
    creds = Creds()
    creds.validate_creds()
    flask_app.secret_key = creds.get_creds("Frontend/Flask/secret_key")
    asyncio.run(main())
