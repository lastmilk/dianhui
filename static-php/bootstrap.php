<?php

$query = (string) (getenv('QUERY_STRING') ?: '');
$method = strtoupper((string) (getenv('REQUEST_METHOD') ?: 'GET'));
$contentType = strtolower((string) (getenv('CONTENT_TYPE') ?: ''));

$_GET = [];
parse_str($query, $_GET);
$_POST = [];
$body = stream_get_contents(STDIN);
if ($method === 'POST' && str_starts_with($contentType, 'application/x-www-form-urlencoded')) {
    parse_str($body, $_POST);
} elseif ($method === 'POST' && str_starts_with($contentType, 'application/json')) {
    $decoded = json_decode($body, true);
    if (is_array($decoded)) {
        $_POST = $decoded;
    }
}
$_REQUEST = array_replace($_GET, $_POST);

$_SERVER['REQUEST_METHOD'] = $method;
$_SERVER['QUERY_STRING'] = $query;
$_SERVER['REQUEST_URI'] = (string) (getenv('REQUEST_URI') ?: '/');
$_SERVER['SCRIPT_NAME'] = (string) (getenv('SCRIPT_NAME') ?: '/');
$_SERVER['SCRIPT_FILENAME'] = (string) (getenv('SCRIPT_FILENAME') ?: '');
$_SERVER['DOCUMENT_ROOT'] = '/site';
$_SERVER['HTTP_HOST'] = (string) (getenv('HTTP_HOST') ?: 'localhost');
$_SERVER['CONTENT_TYPE'] = $contentType;
$_SERVER['CONTENT_LENGTH'] = (string) (getenv('CONTENT_LENGTH') ?: '0');

$_COOKIE = [];
$cookieHeader = (string) (getenv('HTTP_COOKIE') ?: '');
foreach (explode(';', $cookieHeader) as $cookie) {
    $parts = explode('=', trim($cookie), 2);
    if (count($parts) === 2) {
        $_COOKIE[urldecode($parts[0])] = urldecode($parts[1]);
    }
}

session_save_path('/tmp');
